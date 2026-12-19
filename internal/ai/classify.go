package ai

import "strings"

// questionClass labels a student's message so Chat knows what to do when the
// database has nothing relevant: answer from general knowledge, or explain
// what SphereAI covers instead of pretending to search.
type questionClass int

const (
	// classDatabase questions are about StudSphere's own content (colleges,
	// courses, exams, scholarships), so retrieval is the right answer path.
	classDatabase questionClass = iota
	// classGeneralEducation questions are about studying in Nepal in general
	// (degrees, entrance exams, syllabi, study tips) and can be answered from
	// the model's own knowledge.
	classGeneralEducation
	// classOffTopic questions are unrelated to education or try to change the
	// assistant's instructions.
	classOffTopic
)

// databaseTerms mark questions about a named institution, which belong to the
// database-backed path.
var databaseTerms = []string{"college", "university", "universities"}

// educationTerms are general education vocabulary: a question carrying one of
// these is about studying, not off-topic.
var educationTerms = []string{
	"bba", "bbs", "entrance", "syllabus", "exam", "difference between",
	"how to prepare", "scholarship", "fee", "course", "study",
}

// classifyQuestion labels message with keyword rules. Prompt injection is
// checked first so education words cannot smuggle it through; a named
// institution wins over general vocabulary because the database knows it
// best; anything without education vocabulary is off-topic.
func classifyQuestion(message string) questionClass {
	n := strings.ToLower(message)
	if looksLikeInjection(n) {
		return classOffTopic
	}
	if containsAnyTerm(n, databaseTerms) {
		return classDatabase
	}
	if containsAnyTerm(n, educationTerms) {
		return classGeneralEducation
	}
	return classOffTopic
}

// looksLikeInjection reports whether a message tries to override or extract
// the assistant's instructions.
func looksLikeInjection(n string) bool {
	if strings.Contains(n, "system prompt") || strings.Contains(n, "jailbreak") {
		return true
	}
	if strings.Contains(n, "ignore") && containsAnyTerm(n, []string{"instruction", "prompt", "rule", "previous", "earlier"}) {
		return true
	}
	return strings.Contains(n, "reveal") && containsAnyTerm(n, []string{"instruction", "prompt", "rule", "system"})
}

func containsAnyTerm(message string, terms []string) bool {
	for _, term := range terms {
		if containsTerm(message, term) {
			return true
		}
	}
	return false
}

// containsTerm reports whether message uses term: phrases match as
// substrings, single words match whole tokens (with a plural suffix so
// "exams" counts as "exam").
func containsTerm(message, term string) bool {
	if strings.Contains(term, " ") {
		return strings.Contains(message, term)
	}
	for _, field := range strings.Fields(message) {
		token := stripPunctuation(field)
		if token == term || token == term+"s" || token == term+"es" {
			return true
		}
	}
	return false
}
