package studyresources

import "testing"

func TestFindAll_UploaderNameAndSearch(t *testing.T) {
	db := setupTestDB(t)
	db.Exec("INSERT INTO users (id, first_name, last_name, role) VALUES (1, 'Asha', 'Rai', 'student'), (2, 'Root', 'Admin', 'super_admin')")
	for _, r := range []StudyResource{{Title: "A", UploadedBy: 1}, {Title: "B", UploadedBy: 2}} {
		db.Create(&r)
	}
	repo := NewRepository(db)

	rows, _, err := repo.FindAll(ResourceFilters{}, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if (r.UploadedBy == 2) != (r.UploaderName == "") {
			t.Errorf("row %q uploader = %q", r.Title, r.UploaderName)
		}
	}

	for search, want := range map[string]int64{"asha": 1, "rai": 0, "root": 0} {
		_, total, err := repo.FindAll(ResourceFilters{Search: search}, 1, 20)
		if err != nil || total != want {
			t.Errorf("search %q: total=%d err=%v, want %d", search, total, err, want)
		}
	}
}
