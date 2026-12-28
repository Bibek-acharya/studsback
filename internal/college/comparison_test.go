package college

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// A college and an unlinked institution account may share a number. Each must
// resolve to itself, with only its own profile and reviews.
func TestComparisonKeepsCollegesAndInstitutionsApart(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&ComparisonHistory{}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TABLE colleges (id INTEGER PRIMARY KEY, name TEXT, deleted_at DATETIME)`,
		`CREATE TABLE institution_users (id INTEGER PRIMARY KEY, college_id INTEGER, institution_name TEXT, district TEXT, affiliation TEXT, about TEXT, logo_url TEXT, verified BOOLEAN, claimed BOOLEAN, organization_type TEXT, profile_data BLOB, deleted_at DATETIME)`,
		`CREATE TABLE scholarships (id INTEGER PRIMARY KEY, institution_id INTEGER, title TEXT, value TEXT, deadline DATETIME, status TEXT, created_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE reviews (id INTEGER PRIMARY KEY, college_id INTEGER, institution_id INTEGER, ratings BLOB, pros TEXT, cons TEXT, course TEXT, is_published BOOLEAN, created_at DATETIME, deleted_at DATETIME)`,
		`INSERT INTO colleges (id, name) VALUES (2, 'College Two'), (3, 'College Three')`,
		`INSERT INTO institution_users (id, college_id, institution_name, logo_url, verified) VALUES
			(2, 0, 'Institution Two', 'two.png', true), (8, 3, 'Three Account', 'three.png', true), (9, 0, 'Institution Nine', 'nine.png', true)`,
		`INSERT INTO reviews (college_id, institution_id, pros, is_published) VALUES
			(2, 0, 'college', true), (0, 2, 'institution', true), (0, 9, 'other', true)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := &Service{repo: NewRepository(db)}

	got, err := svc.CompareColleges(2, -2)
	if err != nil {
		t.Fatal(err)
	}
	a, b := got.College1, got.College2
	if a.College.ID != 2 || a.College.Name != "College Two" || a.InstitutionID != 0 || a.LogoURL != "" {
		t.Errorf("college 2 took on another record: %+v", a)
	}
	if b.College.ID != 0 || b.College.Name != "Institution Two" || b.InstitutionID != 2 || b.LogoURL != "two.png" {
		t.Errorf("institution 2 resolved wrongly: %+v", b)
	}
	if len(a.Reviews) != 1 || a.Reviews[0].Pros != "college" || len(b.Reviews) != 1 || b.Reviews[0].Pros != "institution" {
		t.Errorf("reviews mixed: %+v / %+v", a.Reviews, b.Reviews)
	}

	// A linked account is its college; an unsigned ID from an old link still resolves.
	got, err = svc.CompareColleges(-8, 9)
	if err != nil {
		t.Fatal(err)
	}
	if got.College1.College.ID != 3 || got.College1.InstitutionID != 8 || got.College2.InstitutionID != 9 {
		t.Errorf("linked or old ID resolved wrongly: %+v", got)
	}
	if _, err := svc.CompareColleges(2, -77); err == nil {
		t.Error("a missing institution must not be found")
	}

	for range 2 {
		if err := svc.LogComparison(2, -2, "College Two", "Institution Two"); err != nil {
			t.Fatal(err)
		}
	}
	var history []ComparisonHistory
	db.Find(&history)
	if len(history) != 1 || history[0].College1ID != -2 || history[0].College2ID != 2 || history[0].ComparisonCount != 2 {
		t.Errorf("history = %+v", history)
	}
}
