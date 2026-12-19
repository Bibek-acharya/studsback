package ai

import (
	"context"
	"errors"
	"reflect"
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
