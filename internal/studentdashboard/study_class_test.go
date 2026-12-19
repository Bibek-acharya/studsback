package studentdashboard

import "testing"

func TestStudyClassDefaultsToEmpty(t *testing.T) {
	e := newCalEnv(t)
	code, out := e.as(7, "GET", "/user/study-class", nil)
	if code != 200 {
		t.Fatalf("status %d", code)
	}
	d := e.data(out)
	if d["level"] != "" || d["faculty"] != "" {
		t.Fatalf("default = %v, want empty", d)
	}
}

func TestStudyClassSaveAndReadBackPerStudent(t *testing.T) {
	e := newCalEnv(t)
	if code, out := e.as(7, "PUT", "/user/study-class", map[string]any{"level": "grade 12", "faculty": "science"}); code != 200 {
		t.Fatalf("save: %d %v", code, out)
	}
	_, out := e.as(7, "GET", "/user/study-class", nil)
	if d := e.data(out); d["level"] != "Grade 12" || d["faculty"] != "Science" {
		t.Fatalf("read back = %v, want canonical Grade 12 / Science", d)
	}
	// Overwrite, not insert a second row.
	e.as(7, "PUT", "/user/study-class", map[string]any{"level": "Bachelor", "faculty": "Law"})
	_, out = e.as(7, "GET", "/user/study-class", nil)
	if d := e.data(out); d["level"] != "Bachelor" || d["faculty"] != "Law" {
		t.Fatalf("after overwrite = %v", d)
	}
	_, other := e.as(8, "GET", "/user/study-class", nil)
	if d := e.data(other); d["level"] != "" {
		t.Fatalf("student 8 saw student 7's class: %v", d)
	}
}

func TestStudyClassRejectsUnknownValuesAndCanBeCleared(t *testing.T) {
	e := newCalEnv(t)
	for _, body := range []map[string]any{
		{"level": "Grade 99", "faculty": "Science"},
		{"level": "Grade 11", "faculty": "Underwater Basket Weaving"},
	} {
		if code, _ := e.as(7, "PUT", "/user/study-class", body); code != 400 {
			t.Errorf("%v -> %d, want 400", body, code)
		}
	}
	e.as(7, "PUT", "/user/study-class", map[string]any{"level": "Master", "faculty": "Law"})
	if code, _ := e.as(7, "PUT", "/user/study-class", map[string]any{"level": "", "faculty": ""}); code != 200 {
		t.Fatalf("clear = %d", code)
	}
	_, out := e.as(7, "GET", "/user/study-class", nil)
	if d := e.data(out); d["level"] != "" || d["faculty"] != "" {
		t.Fatalf("after clear = %v", d)
	}
}

func TestStudyClassIsStudentOnly(t *testing.T) {
	e := newCalEnv(t)
	for _, role := range []string{"institution", "scholarship_provider"} {
		if code, _ := e.do(7, role, "GET", "/user/study-class", nil); code != 403 {
			t.Errorf("%s GET = %d, want 403", role, code)
		}
	}
}
