// Package catalog holds the vocabulary the study-resource and mock-test
// catalogues share: the class levels, faculties and difficulties a student can
// filter by, and the small helpers both packages use to clean facet input.
package catalog

import "strings"

// Levels are the class bands, in teaching order (also the display order).
var Levels = []string{"Grade 10 (SEE)", "Grade 11", "Grade 12", "Bachelor", "Master", "PhD"}

// Faculties are the streams a resource or test can belong to.
var Faculties = []string{
	"School", "Science", "Management", "Humanities", "Education", "Engineering",
	"Medicine & Health", "Law", "IT & Computing", "Agriculture & Forestry",
}

// Difficulties are shared by model papers and mock tests.
var Difficulties = []string{"Easy", "Medium", "Hard"}

// OneOf matches value against a closed set, case-insensitively, and returns the
// canonical spelling. An empty value is valid (not tagged).
func OneOf(value string, allowed []string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", true
	}
	for _, option := range allowed {
		if strings.EqualFold(option, value) {
			return option, true
		}
	}
	return "", false
}

// CleanLabel collapses whitespace and caps a free-text label at max bytes on a
// rune boundary.
func CleanLabel(value string, max int) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) <= max {
		return value
	}
	return strings.TrimSpace(strings.ToValidUTF8(value[:max], ""))
}

// SplitList flattens repeated and comma-separated query values, dropping blanks
// and duplicates, so ?level=a,b and ?level=a&level=b mean the same thing.
func SplitList(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" || seen[part] {
				continue
			}
			seen[part] = true
			out = append(out, part)
		}
	}
	return out
}

// Lower lower-cases every value, for LOWER(column) IN ? comparisons.
func Lower(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = strings.ToLower(v)
	}
	return out
}
