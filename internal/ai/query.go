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
// first; follow-up messages borrow the entities the conversation last
// mentioned, and the extraction model is consulted only when the rules leave
// too little to search for. Any failure falls back to the rule-based plan so
// planning can never fail a chat.
func (s *Service) planQuery(ctx context.Context, message string, history []Message) queryPlan {
	plan := ruleBasedPlan(message)
	plan = resolveFollowUp(message, plan, history)
	if !needsExtraction(plan) || s.provider == nil {
		return plan
	}
	// Extraction is routing work, so it runs on the small router model
	// (LLM_ROUTER_MODEL, defaulting to the answer model).
	if config.AppConfig.RouterModel() == "" {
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
	reply, err := streamOnModel(ectx, s.provider, config.AppConfig.RouterModel(), messages, func(string) {})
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

// capTerms trims a term list to maxQueryTerms, dropping blank terms: an empty
// term would become LIKE '%%' and match every row.
func capTerms(terms []string) []string {
	capped := make([]string, 0, len(terms))
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		capped = append(capped, term)
		if len(capped) == maxQueryTerms {
			break
		}
	}
	return capped
}

// anaphoraTerms point back at the previous turn instead of naming anything.
// English pronouns are stopwords and never reach plan.Terms; the Nepali ones
// survive normalization, so a plan carrying one is a follow-up even when the
// message also names a course.
var anaphoraTerms = map[string]struct{}{
	"there": {}, "its": {}, "same": {}, "tyo": {}, "teta": {},
	"tesko": {}, "tyahi": {}, "tyasko": {}, "yo": {},
}

// hasAnaphor reports whether the raw message points back at the previous turn.
// It checks the message and not the plan because the English anaphors are
// stopwords that normalization drops.
func hasAnaphor(message string) bool {
	lower := strings.ToLower(message)
	if strings.Contains(lower, "that college") {
		return true
	}
	for _, field := range strings.Fields(lower) {
		if _, ok := anaphoraTerms[stripPunctuation(field)]; ok {
			return true
		}
	}
	return false
}

// isFollowUpPlan reports whether a plan may need the previous turn's entities:
// the raw message carries an anaphor, or the plan names no entity at all. A
// plan that names its own course, college or city is a fresh question, not a
// follow-up: "Which colleges offer BIT?" must not be narrowed to the college
// of the previous answer.
func isFollowUpPlan(message string, plan queryPlan) bool {
	if hasAnaphor(message) {
		return true
	}
	return plan.College == "" && plan.Course == "" && plan.Location == ""
}

// resolveFollowUp fills a follow-up plan from the entity the conversation
// last mentioned. A message that names its own entity and carries no anaphor
// is left alone, and a history with nothing recognizable changes nothing.
func resolveFollowUp(message string, plan queryPlan, history []Message) queryPlan {
	if len(history) == 0 || !isFollowUpPlan(message, plan) {
		return plan
	}
	kind, name := lastMentionedEntity(history)
	return fillEntity(plan, kind, name)
}

// lastMentionedEntity scans the conversation newest-first and returns the
// first entity it recognizes: a college or university name, a course, or a
// city.
func lastMentionedEntity(history []Message) (kind, name string) {
	for i := len(history) - 1; i >= 0; i-- {
		content := history[i].Content
		if college := collegeMention(content); college != "" {
			return "college", college
		}
		terms := normalizeTerms(content)
		if course := expandAliases(terms); course != "" {
			return "course", course
		}
		for _, term := range terms {
			if _, ok := knownLocations[term]; ok {
				return "location", capitalize(term)
			}
		}
	}
	return "", ""
}

// fillEntity records a resolved entity on the plan and moves its words to the
// front of the search terms. It never overwrites an entity the message named.
func fillEntity(plan queryPlan, kind, name string) queryPlan {
	if name == "" {
		return plan
	}
	switch kind {
	case "college":
		if plan.College != "" {
			return plan
		}
		plan.College = name
	case "course":
		if plan.Course != "" {
			return plan
		}
		plan.Course = name
	case "location":
		if plan.Location != "" {
			return plan
		}
		plan.Location = name
	default:
		return plan
	}
	plan.Terms = prependEntityTerms(plan.Terms, name)
	return plan
}

// prependEntityTerms puts an entity's normalized words first in the search
// terms, deduplicated and capped, so keyword search matches the entity itself
// and not just the rest of the sentence. A multi-word name is split because
// each LIKE term is matched on its own.
func prependEntityTerms(terms []string, name string) []string {
	entityTerms := normalizeTerms(name)
	if len(entityTerms) == 0 {
		return terms
	}
	seen := make(map[string]struct{}, len(terms)+len(entityTerms))
	merged := make([]string, 0, len(terms)+len(entityTerms))
	for _, term := range append(entityTerms, terms...) {
		if _, ok := seen[term]; ok {
			continue
		}
		seen[term] = struct{}{}
		merged = append(merged, term)
	}
	return capTerms(merged)
}

// questionWords are capitalized only because they start a sentence; they are
// never part of an entity name.
var questionWords = map[string]struct{}{
	"a": {}, "all": {}, "an": {}, "any": {}, "are": {}, "best": {}, "can": {},
	"do": {}, "does": {}, "find": {}, "give": {}, "good": {}, "how": {}, "is": {},
	"list": {}, "show": {}, "tell": {}, "the": {}, "top": {}, "what": {},
	"when": {}, "where": {}, "which": {}, "who": {}, "why": {},
}

// collegeMention pulls a college or university name out of free text, e.g.
// "KIST College & SS offers BIT" -> "KIST College & SS". It returns "" when
// the word stands alone ("which college is best").
func collegeMention(content string) string {
	tokens := strings.Fields(content)
	for i, token := range tokens {
		word := strings.ToLower(trimToken(token))
		if word != "college" && word != "university" {
			continue
		}
		start, end := i, i
		for start > 0 && isNameWord(tokens[start-1]) && !isQuestionWord(tokens[start-1]) {
			start--
		}
		for end+1 < len(tokens) && isNameWord(tokens[end+1]) && !isNameBoundary(tokens[end]) {
			end++
		}
		name := strings.Join(nameWords(tokens[start:end+1]), " ")
		if name == "" || strings.EqualFold(name, word) {
			continue
		}
		return name
	}
	return ""
}

// nameWords trims edge punctuation from each token and drops empty ones.
func nameWords(tokens []string) []string {
	words := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if word := trimToken(token); word != "" {
			words = append(words, word)
		}
	}
	return words
}

// trimToken removes the punctuation that wraps a word inside a sentence.
func trimToken(token string) string {
	return strings.Trim(token, "[](){}.,;:!?\"'")
}

// isNameBoundary reports whether a token ends a name (a list separator or a
// label colon), so expansion must not continue past it.
func isNameBoundary(token string) bool {
	return strings.ContainsAny(token, ",;:")
}

// isNameWord reports whether a token reads as part of a proper name: a
// capitalized word or an ampersand, not a bracketed label or separator.
func isNameWord(token string) bool {
	if strings.ContainsAny(token, ",;:[](){}") {
		return false
	}
	word := trimToken(token)
	if word == "&" {
		return true
	}
	runes := []rune(word)
	return len(runes) > 0 && unicode.IsUpper(runes[0])
}

func isQuestionWord(token string) bool {
	_, ok := questionWords[strings.ToLower(trimToken(token))]
	return ok
}
