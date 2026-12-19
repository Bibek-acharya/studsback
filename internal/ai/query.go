package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"

	"studsphere/backend/internal/shared/config"
)

// maxQueryTerms caps how many search terms one plan carries, so the generated
// SQL stays small no matter how long the student's message is.
const maxQueryTerms = 6

// queryPlanTimeout bounds the optional extraction call: planning is a nicety,
// and a slow model must not eat the chat's budget.
const queryPlanTimeout = 3 * time.Second

// queryPlan is the structured form of a student's question: normalized search
// terms plus the entities the question names. Retrieval searches these terms
// instead of the raw sentence.
type queryPlan struct {
	Terms    []string `json:"terms"`
	College  string   `json:"college,omitempty"`
	Course   string   `json:"course,omitempty"`
	Location string   `json:"location,omitempty"`
}

// searchText renders the plan as one query string for embedding-based search.
func (p queryPlan) searchText() string {
	parts := make([]string, 0, len(p.Terms)+3)
	parts = append(parts, p.Terms...)
	for _, entity := range []string{p.College, p.Course, p.Location} {
		if entity != "" {
			parts = append(parts, entity)
		}
	}
	return strings.Join(parts, " ")
}

// courseAliases maps the acronyms and spellings students type to canonical
// course names.
var courseAliases = map[string]string{
	"csit":       "BSc CSIT",
	"b.sc. csit": "BSc CSIT",
	"bsc csit":   "BSc CSIT",
	"bit":        "BIT",
	"bca":        "BCA",
	"bba":        "BBA",
	"bim":        "BIM",
	"bbs":        "BBS",
	"barch":      "B.Arch",
	"mbbs":       "MBBS",
	"bpharm":     "B.Pharm",
}

// knownLocations are the cities and districts students ask about; a term from
// this set becomes the plan's Location.
var knownLocations = map[string]struct{}{
	"kathmandu": {}, "lalitpur": {}, "bhaktapur": {}, "pokhara": {},
	"chitwan": {}, "biratnagar": {}, "birgunj": {}, "butwal": {},
	"dharan": {}, "hetauda": {}, "banepa": {}, "janakpur": {}, "nepalgunj": {},
}

// queryStopwords are English function words and question filler that would only
// add noise to a LIKE search.
var queryStopwords = map[string]struct{}{
	"a": {}, "about": {}, "after": {}, "all": {}, "also": {}, "am": {}, "an": {},
	"and": {}, "any": {}, "are": {}, "as": {}, "at": {}, "be": {}, "been": {},
	"before": {}, "best": {}, "between": {}, "both": {}, "but": {}, "by": {},
	"can": {}, "could": {}, "did": {}, "do": {}, "does": {}, "doing": {},
	"don't": {}, "dont": {}, "each": {}, "few": {}, "find": {}, "for": {},
	"from": {}, "get": {}, "give": {}, "had": {}, "has": {}, "have": {},
	"he": {}, "her": {}, "here": {}, "hers": {}, "him": {}, "his": {},
	"how": {}, "i": {}, "if": {}, "in": {}, "into": {}, "is": {}, "it": {},
	"its": {}, "just": {}, "know": {}, "like": {}, "look": {}, "looking": {},
	"many": {}, "me": {}, "more": {}, "most": {}, "much": {}, "my": {},
	"need": {}, "of": {}, "offer": {}, "offers": {}, "on": {}, "or": {},
	"our": {}, "please": {}, "show": {}, "so": {}, "some": {}, "such": {},
	"tell": {}, "than": {}, "that": {}, "the": {}, "their": {}, "them": {},
	"then": {}, "there": {}, "these": {}, "they": {}, "this": {}, "those": {},
	"to": {}, "too": {}, "us": {}, "very": {}, "want": {}, "was": {},
	"we": {}, "were": {}, "what": {}, "when": {}, "where": {}, "which": {},
	"who": {}, "why": {}, "will": {}, "with": {}, "would": {}, "you": {},
	"your": {},
}

// normalizeTerms lowercases a message, strips punctuation and English
// stopwords, and keeps at most maxQueryTerms meaningful tokens. Devanagari
// words are dropped from the SQL term list (they are translated before
// retrieval by the Nepali support) but the original message is still available
// for language detection.
func normalizeTerms(message string) []string {
	terms := make([]string, 0, maxQueryTerms)
	for _, field := range strings.Fields(strings.ToLower(message)) {
		token := stripPunctuation(field)
		if token == "" || containsDevanagari(token) {
			continue
		}
		if _, stop := queryStopwords[token]; stop {
			continue
		}
		terms = append(terms, token)
		if len(terms) == maxQueryTerms {
			break
		}
	}
	return terms
}

// stripPunctuation keeps only letters and digits, so "B.Sc." becomes "bsc".
func stripPunctuation(token string) string {
	var b strings.Builder
	for _, r := range token {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func containsDevanagari(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Devanagari) {
			return true
		}
	}
	return false
}

// expandAliases returns the canonical course name for the first known alias in
// terms, or "" when no term names a course. Multi-word aliases ("bsc csit")
// are matched before single words.
func expandAliases(terms []string) string {
	for n := len(terms); n > 0; n-- {
		for i := 0; i+n <= len(terms); i++ {
			if canonical, ok := courseAliases[strings.Join(terms[i:i+n], " ")]; ok {
				return canonical
			}
		}
	}
	return ""
}

// ruleBasedPlan builds a plan without any model call.
func ruleBasedPlan(message string) queryPlan {
	plan := queryPlan{Terms: normalizeTerms(message)}
	plan.Course = expandAliases(plan.Terms)
	for _, term := range plan.Terms {
		if _, ok := knownLocations[term]; ok {
			plan.Location = capitalize(term)
			break
		}
	}
	return plan
}

// needsExtraction reports whether the rule-based plan is too thin to search
// with: no terms, a single term, or nothing that names a course.
func needsExtraction(plan queryPlan) bool {
	return len(plan.Terms) < 2 && plan.Course == ""
}

// planQuery turns a message into search terms and entities. It is rule-based
// first; the extraction model is consulted only when the rules leave too
// little to search for, and any failure falls back to the rule-based plan so
// planning can never fail a chat.
//
// history is where follow-up pronoun resolution will happen (a later task);
// for now the message is planned on its own.
func (s *Service) planQuery(ctx context.Context, message string, history []Message) queryPlan {
	plan := ruleBasedPlan(message)
	if !needsExtraction(plan) || s.provider == nil {
		return plan
	}
	// LLMModel is the only model configured today. The dedicated routing model
	// will replace it here once it exists.
	if config.AppConfig == nil || config.AppConfig.LLMModel == "" {
		return plan
	}

	extracted, err := s.extractQueryPlan(ctx, message)
	if err != nil {
		log.Printf("ai: query extraction failed, using rule-based plan: %v", err)
		return plan
	}
	return mergePlans(plan, extracted)
}

// queryExtractionPrompt asks for the same shape as queryPlan. It is a small
// JSON-only instruction so even a cheap model can follow it.
const queryExtractionPrompt = `You extract search terms from a student's message for a Nepali college-search database.
Reply with ONE JSON object and nothing else:
{"terms":["..."],"college":"","course":"","location":""}
Rules:
- terms: up to 6 short English keywords (course acronyms, college names, cities, topics like fees or scholarships).
- college, course, location: only when the message explicitly names one, else "".
- Translate Nepali or mixed-language keywords to English in terms.
- Never include stopwords or the whole sentence in terms.`

func (s *Service) extractQueryPlan(ctx context.Context, message string) (queryPlan, error) {
	if err := s.acquireLLMSlot(ctx); err != nil {
		return queryPlan{}, err
	}
	defer s.releaseLLMSlot()

	ectx, cancel := context.WithTimeout(ctx, queryPlanTimeout)
	defer cancel()

	messages := []Message{
		{Role: "system", Content: queryExtractionPrompt},
		{Role: "user", Content: message},
	}
	reply, err := s.provider.StreamChat(ectx, messages, func(string) {})
	if err != nil {
		return queryPlan{}, err
	}

	var plan queryPlan
	if err := json.Unmarshal([]byte(extractJSONObject(reply)), &plan); err != nil {
		return queryPlan{}, fmt.Errorf("parse query plan: %w", err)
	}
	return plan, nil
}

// mergePlans overlays the model's extraction on the rule-based plan, keeping
// rule-based values the model left empty.
func mergePlans(base, extra queryPlan) queryPlan {
	if len(extra.Terms) > 0 {
		base.Terms = capTerms(extra.Terms)
	}
	if extra.College != "" {
		base.College = extra.College
	}
	if extra.Course != "" {
		base.Course = extra.Course
	}
	if extra.Location != "" {
		base.Location = extra.Location
	}
	return base
}

func capTerms(terms []string) []string {
	if len(terms) > maxQueryTerms {
		return terms[:maxQueryTerms]
	}
	return terms
}
