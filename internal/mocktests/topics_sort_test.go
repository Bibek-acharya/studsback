package mocktests

import (
	"strings"
	"testing"
)

func TestQuestionTopicRoundTripsAndIsCapped(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(NewRepository(db))

	req := validRequest("Topics")
	req.Questions[0].Topic = "  Kinematics  "
	req.Questions[1].Topic = strings.Repeat("x", 200)
	created, err := svc.CreateTest(req, 1)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := created.Questions[0].Topic; got != "Kinematics" {
		t.Errorf("topic = %q, want trimmed %q", got, "Kinematics")
	}
	if got := len(created.Questions[1].Topic); got != maxTopicBytes {
		t.Errorf("long topic length = %d, want %d", got, maxTopicBytes)
	}

	public, err := svc.GetPublicTest(created.ID)
	if err != nil {
		t.Fatalf("public detail: %v", err)
	}
	if public.Questions[0].Topic != "Kinematics" {
		t.Errorf("public topic = %q", public.Questions[0].Topic)
	}
	if public.TotalMarks != len(public.Questions) {
		t.Errorf("total_marks = %d, want %d", public.TotalMarks, len(public.Questions))
	}
}

func TestListSortOrders(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(NewRepository(db))

	seed := func(title string, minutes int, attempts int) uint {
		req := validRequest(title)
		req.DurationMinutes = intPtr(minutes)
		dto, err := svc.CreateTest(req, 1)
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		if err := db.Model(&MockTest{}).Where("id = ?", dto.ID).Update("attempts", attempts).Error; err != nil {
			t.Fatalf("set attempts: %v", err)
		}
		return dto.ID
	}
	unspecified := seed("Unspecified", 0, 1)
	long := seed("Long", 120, 5)
	short := seed("Short", 15, 9)

	order := func(sort string) []uint {
		items, _, err := svc.GetTests(TestFilters{PublishedOnly: true, Sort: sort}, 1, 20)
		if err != nil {
			t.Fatalf("list %q: %v", sort, err)
		}
		ids := make([]uint, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		return ids
	}
	equal := func(a, b []uint) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	if got, want := order(SortPopular), []uint{short, long, unspecified}; !equal(got, want) {
		t.Errorf("popular = %v, want %v", got, want)
	}
	if got, want := order(SortShortest), []uint{short, long, unspecified}; !equal(got, want) {
		t.Errorf("shortest = %v, want %v (unspecified last)", got, want)
	}
	if got, want := order(SortNewest), []uint{short, long, unspecified}; !equal(got, want) {
		t.Errorf("newest = %v, want %v", got, want)
	}
	if got, want := order("'; DROP TABLE mock_tests;--"), order(SortNewest); !equal(got, want) {
		t.Errorf("unknown sort should fall back to newest, got %v", got)
	}
}

func TestMockTestFacetsValidateFilterAndCount(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(NewRepository(db))

	mk := func(title, level, faculty, difficulty string, minutes int) {
		req := validRequest(title)
		req.DurationMinutes = intPtr(minutes)
		req.TestFacets = TestFacets{Level: level, Faculty: faculty, Subject: "Physics", Difficulty: difficulty, TestType: "Full-length"}
		if _, err := svc.CreateTest(req, 1); err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
	}
	mk("Easy short", "grade 12", "Science", "easy", 30)
	mk("Hard long", "Bachelor", "Engineering", "Hard", 120)

	bad := validRequest("Bad")
	bad.TestFacets = TestFacets{Level: "Grade 99"}
	if _, err := svc.CreateTest(bad, 1); err != ErrInvalidLevel {
		t.Errorf("bad level err = %v", err)
	}

	ids := func(f FacetFilters) int {
		_, total, err := svc.GetTests(TestFilters{PublishedOnly: true, Facets: f}, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		return int(total)
	}
	if got := ids(FacetFilters{Levels: []string{"Grade 12", "Bachelor"}}); got != 2 {
		t.Errorf("two levels = %d, want 2", got)
	}
	if got := ids(FacetFilters{Levels: []string{"Bachelor"}, Difficulties: []string{"Hard"}}); got != 1 {
		t.Errorf("level AND difficulty = %d, want 1", got)
	}
	if got := ids(FacetFilters{Durations: []string{"under-60"}}); got != 1 {
		t.Errorf("under-60 = %d, want 1", got)
	}
	if got := ids(FacetFilters{Durations: []string{"nonsense"}}); got != 0 {
		t.Errorf("unknown bucket = %d, want 0", got)
	}

	options, err := NewRepository(db).FacetOptions(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if lv := options["level"]; len(lv) != 2 || lv[0].Value != "Grade 12" || lv[1].Value != "Bachelor" {
		t.Errorf("levels in teaching order = %+v", lv)
	}
	if d := options["difficulty"]; len(d) != 2 || d[0].Value != "Easy" {
		t.Errorf("difficulty order = %+v", d)
	}
}
