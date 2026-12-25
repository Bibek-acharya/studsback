package institution

import "testing"

func TestStandaloneAdmissionInstitution(t *testing.T) {
	data := `{"institution_name":"Gandaki University","institution_location":"Pokhara","institution_link":"https://x.test"}`
	page := &AdmissionPage{ID: 7, Title: "Admission 2083", Data: &data}
	got := standaloneAdmissionInstitution(page)
	if got.Name != "Gandaki University" || got.Location != "Pokhara" || got.Website != "https://x.test" || got.AdmissionPageID != 7 {
		t.Fatalf("unexpected %+v", got)
	}
	page.Data = nil
	if got := standaloneAdmissionInstitution(page); got.Name != "Admission 2083" {
		t.Fatalf("expected title fallback, got %q", got.Name)
	}
}
