package ratings

import (
	"errors"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setup(t *testing.T) *Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE users (id integer primary key, first_name text, last_name text, deleted_at datetime)`,
		`CREATE TABLE study_resources (id integer primary key, is_published numeric, uploaded_by integer, rating_avg real default 0, rating_count integer default 0, deleted_at datetime)`,
		`CREATE TABLE mock_tests (id integer primary key, is_published numeric, created_by integer, rating_avg real default 0, rating_count integer default 0, deleted_at datetime)`,
		`INSERT INTO users (id, first_name, last_name) VALUES (1,'Asha','Rai'),(2,'Bikash','Thapa'),(3,'Chhaya','Gurung')`,
		`INSERT INTO study_resources (id, is_published, uploaded_by) VALUES (10,1,3),(11,0,3)`,
		`INSERT INTO mock_tests (id, is_published, created_by) VALUES (20,1,0)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AutoMigrate(&Review{}); err != nil {
		t.Fatal(err)
	}
	return NewRepository(db)
}

func TestCleanValidates(t *testing.T) {
	if _, err := Clean(0, nil, ""); !errors.Is(err, ErrInvalidStars) {
		t.Fatalf("stars 0: %v", err)
	}
	if _, err := Clean(5, []string{"Has errors"}, ""); !errors.Is(err, ErrInvalidTag) {
		t.Fatalf("negative tag on 5 stars: %v", err)
	}
	if _, err := Clean(2, []string{"has errors", "Has errors"}, " ok "); err != nil {
		t.Fatalf("valid: %v", err)
	}
	long := make([]rune, MaxBodyRunes+1)
	for i := range long {
		long[i] = 'x'
	}
	if _, err := Clean(3, nil, string(long)); !errors.Is(err, ErrBodyTooLong) {
		t.Fatalf("long body: %v", err)
	}
}

func TestUpsertRecomputesScoreAndEditsInPlace(t *testing.T) {
	r := setup(t)
	in5, _ := Clean(5, []string{"Well organised"}, "great")
	in3, _ := Clean(3, nil, "")
	if _, err := r.Upsert(TargetResource, 10, 1, in5); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Upsert(TargetResource, 10, 2, in3); err != nil {
		t.Fatal(err)
	}
	var row struct {
		RatingAvg   float64
		RatingCount int
	}
	r.db.Table("study_resources").Where("id = 10").Scan(&row)
	if row.RatingAvg != 4.0 || row.RatingCount != 2 {
		t.Fatalf("score = %+v", row)
	}
	// Editing replaces, never adds.
	in1, _ := Clean(1, nil, "")
	r.Upsert(TargetResource, 10, 2, in1)
	s, _ := r.Summarize(TargetResource, 10)
	if s.Count != 2 || s.Average != 3.0 || s.Distribution[0] != 1 || s.Distribution[4] != 1 {
		t.Fatalf("summary = %+v", s)
	}
	if err := r.Delete(TargetResource, 10, 2); err != nil {
		t.Fatal(err)
	}
	r.db.Table("study_resources").Where("id = 10").Scan(&row)
	if row.RatingCount != 1 || row.RatingAvg != 5.0 {
		t.Fatalf("after delete = %+v", row)
	}
	if err := r.Delete(TargetResource, 10, 2); !errors.Is(err, ErrNoReview) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestEligibility(t *testing.T) {
	r := setup(t)
	if err := r.Eligible(TargetResource, 10, 3); !errors.Is(err, ErrOwnItem) {
		t.Fatalf("own upload: %v", err)
	}
	if err := r.Eligible(TargetResource, 11, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unpublished: %v", err)
	}
	if err := r.Eligible(TargetResource, 99, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := r.Eligible(TargetMockTest, 20, 1); err != nil {
		t.Fatalf("mock test: %v", err)
	}
}

func TestListShowsDisplayNameAndMarksMine(t *testing.T) {
	r := setup(t)
	in, _ := Clean(4, []string{"Easy to read"}, "")
	r.Upsert(TargetMockTest, 20, 1, in)
	entries, err := r.List(TargetMockTest, 20, 1, "", 1, 10)
	if err != nil || len(entries) != 1 {
		t.Fatalf("list: %v %v", entries, err)
	}
	if entries[0].Author != "Asha R." || !entries[0].Mine || entries[0].Tags[0] != "Easy to read" {
		t.Fatalf("entry = %+v", entries[0])
	}
	other, _ := r.List(TargetMockTest, 20, 2, "", 1, 10)
	if other[0].Mine {
		t.Fatal("must not mark someone else's review as mine")
	}
}
