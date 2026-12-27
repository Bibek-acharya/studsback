package studyresources

import (
	"testing"
	"time"
)

func seedFacetResources(t *testing.T) *Repository {
	t.Helper()
	db := setupTestDB(t)
	rows := []StudyResource{
		{Title: "A", ResourceType: "Study Notes", Level: "Grade 12", Faculty: "Science", Subject: "Physics", Board: "NEB", Language: "English", Pages: 40, Downloads: 5, FileName: "a.pdf", FilePath: "a", FileURL: "a", IsPublished: true},
		{Title: "B", ResourceType: "Study Notes", Level: "Bachelor", Faculty: "Management", Subject: "Accountancy", Board: "TU", Language: "Nepali", Pages: 90, Downloads: 50, FileName: "b.docx", FilePath: "b", FileURL: "b", IsPublished: true},
		{Title: "C", ResourceType: "Past Questions", Level: "Grade 12", Faculty: "Science", Subject: "Chemistry", Board: "NEB", Year: "2025", ExamMinutes: 75, FileName: "c.pdf", FilePath: "c", FileURL: "c", IsPublished: true},
		{Title: "Draft", ResourceType: "Study Notes", Level: "Grade 12", Faculty: "Science", Subject: "Physics", FileName: "d.pdf", FilePath: "d", FileURL: "d", IsPublished: false},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	// A row created long ago, for the date filter.
	old := StudyResource{Title: "Old", ResourceType: "Study Notes", Level: "Grade 12", FileName: "o.pdf", FilePath: "o", FileURL: "o", IsPublished: true}
	db.Create(&old)
	db.Model(&StudyResource{}).Where("id = ?", old.ID).Update("created_at", time.Now().AddDate(-2, 0, 0))
	// Gorm's default:true column needs an explicit false for the draft.
	db.Model(&StudyResource{}).Where("title = ?", "Draft").Update("is_published", false)
	return NewRepository(db)
}

func titles(rows []StudyResource) map[string]bool {
	out := map[string]bool{}
	for _, r := range rows {
		out[r.Title] = true
	}
	return out
}

func TestFacetFiltersAreORWithinAndANDAcross(t *testing.T) {
	repo := seedFacetResources(t)
	rows, total, err := repo.FindAll(ResourceFilters{PublishedOnly: true, Facets: FacetFilters{
		Levels:    []string{"grade 12", "Bachelor"}, // case-insensitive, OR within
		Faculties: []string{"Science"},              // AND across
	}}, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	got := titles(rows)
	if total != 2 || !got["A"] || !got["C"] {
		t.Fatalf("got %v total=%d, want A and C", got, total)
	}
	if got["Draft"] {
		t.Fatal("a draft leaked through a facet filter")
	}
}

func TestFacetFileTypeAndDurationAndDate(t *testing.T) {
	repo := seedFacetResources(t)
	run := func(f FacetFilters) map[string]bool {
		rows, _, err := repo.FindAll(ResourceFilters{PublishedOnly: true, Facets: f}, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		return titles(rows)
	}
	if got := run(FacetFilters{FileTypes: []string{"DOC"}}); len(got) != 1 || !got["B"] {
		t.Errorf("DOC filter = %v, want only B", got)
	}
	if got := run(FacetFilters{FileTypes: []string{"EXE"}}); len(got) != 0 {
		t.Errorf("unknown file type should match nothing, got %v", got)
	}
	if got := run(FacetFilters{Durations: []string{"60-90"}}); len(got) != 1 || !got["C"] {
		t.Errorf("60-90 filter = %v, want only C", got)
	}
	if got := run(FacetFilters{WithinDays: 30}); got["Old"] || !got["A"] {
		t.Errorf("date filter = %v, want recent rows only", got)
	}
}

func TestFacetSortAndHostileValue(t *testing.T) {
	repo := seedFacetResources(t)
	order := func(sort string) []string {
		rows, _, err := repo.FindAll(ResourceFilters{PublishedOnly: true, Type: "Study Notes", Facets: FacetFilters{Sort: sort}}, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.Title)
		}
		return out
	}
	if got := order(SortPopular); got[0] != "B" {
		t.Errorf("popular first = %v, want B", got)
	}
	if got := order(SortPages); got[0] != "B" {
		t.Errorf("pages first = %v, want B", got)
	}
	if got := order("1; DROP TABLE study_resources"); len(got) == 0 {
		t.Error("hostile sort value should fall back to the default order")
	}
}

func TestFacetOptionsCountPublishedRowsOfOneType(t *testing.T) {
	repo := seedFacetResources(t)
	options, err := repo.FacetOptions("Study Notes", FacetFilters{})
	if err != nil {
		t.Fatal(err)
	}
	levels := options["level"]
	// Teaching order, drafts excluded: Grade 12 holds A and Old, Bachelor holds B.
	if len(levels) != 2 || levels[0].Value != "Grade 12" || levels[0].Count != 2 || levels[1].Value != "Bachelor" {
		t.Errorf("levels = %+v", levels)
	}
	for _, o := range options["subject"] {
		if o.Value == "Chemistry" {
			t.Error("a subject from another collection leaked into the options")
		}
	}
}

func TestFacetOptionsNarrowOnlySubjects(t *testing.T) {
	repo := seedFacetResources(t)
	options, err := repo.FacetOptions("Study Notes", FacetFilters{Levels: []string{"Bachelor"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(options["subject"]) != 1 {
		t.Errorf("subjects = %+v, want only the Bachelor one", options["subject"])
	}
	if len(options["level"]) != 2 {
		t.Errorf("levels = %+v, want them all", options["level"])
	}
}

func TestApplyFacetsValidates(t *testing.T) {
	var r StudyResource
	if err := applyFacets(&r, Facets{Level: "grade 12", Faculty: "science", Difficulty: "hard", Subject: "  Applied   Physics "}); err != nil {
		t.Fatal(err)
	}
	if r.Level != "Grade 12" || r.Faculty != "Science" || r.Difficulty != "Hard" || r.Subject != "Applied Physics" {
		t.Errorf("normalized facets = %+v", r)
	}
	if err := applyFacets(&r, Facets{Level: "Grade 99"}); err != ErrInvalidLevel {
		t.Errorf("bad level err = %v", err)
	}
	if err := applyFacets(&r, Facets{Faculty: "Wizardry"}); err != ErrInvalidFaculty {
		t.Errorf("bad faculty err = %v", err)
	}
	if err := applyFacets(&r, Facets{Pages: -1}); err != ErrInvalidFacetCount {
		t.Errorf("negative pages err = %v", err)
	}
	if got := splitList([]string{"a,b", "b", " c "}); len(got) != 3 {
		t.Errorf("splitList = %v", got)
	}
}

func TestMinRatingAndRatingSort(t *testing.T) {
	repo := seedFacetResources(t)
	repo.db.Model(&StudyResource{}).Where("title = ?", "A").Updates(map[string]interface{}{"rating_avg": 4.6, "rating_count": 10})
	repo.db.Model(&StudyResource{}).Where("title = ?", "B").Updates(map[string]interface{}{"rating_avg": 4.1, "rating_count": 3})
	got, _, err := repo.FindAll(ResourceFilters{PublishedOnly: true, Facets: FacetFilters{MinRating: 4.5}}, 1, 20)
	if err != nil || len(got) != 1 || got[0].Title != "A" {
		t.Fatalf("min rating 4.5: %v %v", titles(got), err)
	}
	got, _, _ = repo.FindAll(ResourceFilters{PublishedOnly: true, Facets: FacetFilters{MinRating: 4}}, 1, 20)
	if len(got) != 2 {
		t.Fatalf("min rating 4: %v", titles(got))
	}
	got, _, _ = repo.FindAll(ResourceFilters{PublishedOnly: true, Facets: FacetFilters{Sort: SortRating}}, 1, 20)
	if got[0].Title != "A" || got[1].Title != "B" {
		t.Fatalf("rating sort: %s %s", got[0].Title, got[1].Title)
	}
}

func TestVideoLengthBucketsUseDurationSeconds(t *testing.T) {
	repo := seedFacetResources(t)
	repo.db.Model(&StudyResource{}).Where("title = ?", "A").Update("duration_seconds", 600)
	got, _, err := repo.FindAll(ResourceFilters{PublishedOnly: true, Facets: FacetFilters{Durations: []string{"under-15"}}}, 1, 20)
	if err != nil || len(got) != 1 || got[0].Title != "A" {
		t.Fatalf("under 15 min: %v %v", titles(got), err)
	}
}
