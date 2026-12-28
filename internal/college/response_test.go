package college

import "testing"

func TestCollegeResponseKeepsAffiliationName(t *testing.T) {
	ids := []byte(`[1]`)
	named := buildCollegeResponse(College{Affiliation: "Tribhuvan University", UniversityAffiliations: ids})
	if named.Affiliation != "Tribhuvan University" {
		t.Fatalf("affiliation = %q, want the stored name", named.Affiliation)
	}
	unnamed := buildCollegeResponse(College{UniversityAffiliations: ids})
	if unnamed.Affiliation != "University IDs: [1]" {
		t.Fatalf("affiliation = %q, want the ID fallback", unnamed.Affiliation)
	}
}
