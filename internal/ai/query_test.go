package ai

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"studsphere/backend/internal/shared/config"
)

func TestNormalizeTerms(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"Which colleges in Kathmandu offer BSc CSIT and what are their fees?", []string{"colleges", "kathmandu", "bsc", "csit", "fees"}},
		{"Tell me about KIST College", []string{"kist", "college"}},
		{"काठमाडौंमा BBA पढ्न कुन कलेज राम्रो छ?", []string{"bba"}},
	}
	for _, c := range cases {
		if got := normalizeTerms(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("normalizeTerms(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestAliasExpansion(t *testing.T) {
	if got := expandAliases([]string{"csit"}); got != "BSc CSIT" {
		t.Fatalf("got %q", got)
	}
}

func TestCapTermsDropsBlankTerms(t *testing.T) {
	got := capTerms([]string{" bit ", "", "  ", "fees", "a", "b", "c", "d"})
	want := []string{"bit", "fees", "a", "b", "c", "d"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("capTerms = %v, want %v", got, want)
	}
}

// failingProvider stands in for an extraction model that cannot be reached.
type failingProvider struct{ err error }

func (p failingProvider) StreamChat(context.Context, []Message, func(string)) (string, error) {
	return "", p.err
}

func withPlanningModel(t *testing.T) {
	t.Helper()
	prev := config.AppConfig
	config.AppConfig = &config.Config{LLMModel: "test-model"}
	t.Cleanup(func() { config.AppConfig = prev })
}

func TestPlanQuerySkipsExtractionForClearQuery(t *testing.T) {
	withPlanningModel(t)
	s := newFakeService(&fakeProvider{reply: `{"terms":["wrong"]}`})

	plan := s.planQuery(context.Background(), "KIST College Kathmandu fees", nil)
	want := []string{"kist", "college", "kathmandu", "fees"}
	if !reflect.DeepEqual(plan.Terms, want) {
		t.Fatalf("Terms = %v, want %v (the provider must not be consulted)", plan.Terms, want)
	}
}

func TestPlanQueryUsesExtractedEntities(t *testing.T) {
	withPlanningModel(t)
	s := newFakeService(&fakeProvider{reply: `{"terms":["kist","fees"],"college":"KIST College","location":"Kathmandu"}`})

	plan := s.planQuery(context.Background(), "fees there?", nil)
	if !reflect.DeepEqual(plan.Terms, []string{"kist", "fees"}) {
		t.Fatalf("Terms = %v, want the extracted [kist fees]", plan.Terms)
	}
	if plan.College != "KIST College" || plan.Location != "Kathmandu" {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestPlanQueryFallsBackOnExtractionError(t *testing.T) {
	withPlanningModel(t)
	s := newFakeService(failingProvider{err: errors.New("provider down")})

	plan := s.planQuery(context.Background(), "fees?", nil)
	if !reflect.DeepEqual(plan.Terms, []string{"fees"}) {
		t.Fatalf("Terms = %v, want the rule-based [fees]", plan.Terms)
	}
}

func TestResolveFollowUpUsesPreviousCollege(t *testing.T) {
	history := []Message{
		{Role: "user", Content: "KIST"},
		{Role: "assistant", Content: "KIST College & SS ... offers BIT ..."},
	}
	plan := queryPlan{Terms: []string{"fee", "bit"}}
	got := resolveFollowUp("fee bit", plan, history)
	if got.College != "KIST College & SS" {
		t.Fatalf("College = %q, want KIST College & SS", got.College)
	}
}

// "there" is a stopword, so a course-named follow-up must resolve even though
// no anaphor survives in the plan.
func TestResolveFollowUpUsesPreviousCollegeWhenCourseNamed(t *testing.T) {
	history := []Message{
		{Role: "user", Content: "KIST"},
		{Role: "assistant", Content: "KIST College & SS ... offers BIT ..."},
	}
	const message = "What is the fee for BIT there?"
	plan := ruleBasedPlan(message)
	got := resolveFollowUp(message, plan, history)
	if got.College != "KIST College & SS" {
		t.Fatalf("College = %q, want KIST College & SS", got.College)
	}
}

// A fresh course question names its own entity, so it must not be narrowed to
// the college of the previous answer.
func TestResolveFollowUpDoesNotAnchorFreshCourseQuestion(t *testing.T) {
	history := []Message{{Role: "assistant", Content: "KIST College & SS offers BIT."}}
	const message = "Which colleges offer BIT?"
	plan := ruleBasedPlan(message)
	got := resolveFollowUp(message, plan, history)
	if got.College != "" {
		t.Fatalf("College = %q, want it left empty for a fresh question", got.College)
	}
}

func TestResolveFollowUpUsesPreviousCourse(t *testing.T) {
	history := []Message{{Role: "assistant", Content: "We found BIT and BCA programs."}}
	plan := queryPlan{Terms: []string{"fee"}}
	got := resolveFollowUp("fee", plan, history)
	if got.Course != "BIT" {
		t.Fatalf("Course = %q, want BIT", got.Course)
	}
}

func TestResolveFollowUpKeepsExplicitEntity(t *testing.T) {
	history := []Message{{Role: "assistant", Content: "KIST College offers BIT."}}
	plan := queryPlan{College: "Pulchowk Campus", Terms: []string{"fee"}}
	got := resolveFollowUp("fee", plan, history)
	if got.College != "Pulchowk Campus" {
		t.Fatalf("College = %q, want the named Pulchowk Campus", got.College)
	}
}

func TestPlanQueryResolvesFollowUpFromHistory(t *testing.T) {
	withPlanningModel(t)
	s := newFakeService(&fakeProvider{reply: `{"terms":["wrong"]}`})
	history := []Message{{Role: "assistant", Content: "KIST College offers BIT"}}

	plan := s.planQuery(context.Background(), "fees there", history)
	if plan.College != "KIST College" {
		t.Fatalf("College = %q, want KIST College", plan.College)
	}
	if len(plan.Terms) == 0 || plan.Terms[0] != "kist" {
		t.Fatalf("Terms = %v, want the resolved entity first", plan.Terms)
	}
}

func TestPlanningHistoryAppendsLastContext(t *testing.T) {
	s := &Service{}
	s.rememberContext("ses1", []contextResult{
		{Type: "college", Title: "KIST College"},
		{Type: "course", Title: "BIT"},
	})
	history := []Message{{Role: "user", Content: "hi"}}

	got := s.planningHistory("ses1", history)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Content != "hi" {
		t.Fatalf("history not preserved: %#v", got)
	}
	if !strings.Contains(got[1].Content, "KIST College") || !strings.Contains(got[1].Content, "BIT") {
		t.Fatalf("last message = %q, want the retrieved titles", got[1].Content)
	}
}

func TestKeywordSearchMatchesIndividualTerms(t *testing.T) {
	s := &Service{db: seededDB(t)}

	items := s.keywordSearch(context.Background(), []string{"kist", "fees"})
	if len(items) == 0 {
		t.Fatal("no items, want the KIST College row")
	}
	if items[0].Title != "KIST College" {
		t.Fatalf("Title = %q, want KIST College", items[0].Title)
	}
}

func TestKeywordSearchTreatsWildcardsLiterally(t *testing.T) {
	s := &Service{db: seededDB(t)}

	// Unescaped, "%" would be LIKE '%%' and match every row.
	if items := s.keywordSearch(context.Background(), []string{"%"}); len(items) != 0 {
		t.Fatalf("got %d items, want none: %% must not match every row", len(items))
	}
	// "_" is the single-character wildcard; it must be literal too.
	if items := s.keywordSearch(context.Background(), []string{"___"}); len(items) != 0 {
		t.Fatalf("got %d items, want none: _ must not match any character", len(items))
	}
}
