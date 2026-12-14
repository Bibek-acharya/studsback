package auth

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestDashboardOverviewCountsRealRows(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&User{}, &InstitutionUser{}, &ScholarshipProviderUser{}, &EducationEntry{}); err != nil {
		t.Fatal(err)
	}
	// Another module owns this table; a minimal copy is enough here.
	if err := db.Exec(`CREATE TABLE study_resources (
		id INTEGER PRIMARY KEY, title TEXT, resource_type TEXT,
		approval_status TEXT, created_at DATETIME, deleted_at DATETIME)`).Error; err != nil {
		t.Fatal(err)
	}
	db.Exec(`INSERT INTO study_resources (title, resource_type, approval_status, created_at)
		VALUES ('Physics notes', 'study-notes', 'pending_review', CURRENT_TIMESTAMP),
		       ('Old notes', 'study-notes', 'approved', CURRENT_TIMESTAMP)`)

	a := User{Email: "a@x.com", FirstName: "Asha", LastName: "K", Role: "student"}
	b := User{Email: "b@x.com", FirstName: "Bikash", LastName: "T", Role: "student"}
	admin := User{Email: "s@x.com", FirstName: "Super", LastName: "Admin", Role: "superadmin"}
	for _, u := range []*User{&a, &b, &admin} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Asha moved from Grade 12 to Bachelor: only the latest entry counts.
	db.Create(&EducationEntry{UserID: a.ID, Level: "Grade 12"})
	db.Create(&EducationEntry{UserID: a.ID, Level: "Bachelor"})
	db.Create(&InstitutionUser{InstitutionName: "Pending College", Email: "p@x.com", Status: "pending"})

	got, err := NewRepository(db).DashboardOverview()
	if err != nil {
		t.Fatal(err)
	}
	if got.PendingResources != 1 {
		t.Fatalf("pending resources = %d, want 1", got.PendingResources)
	}
	levels := map[string]int64{}
	for _, l := range got.StudentsByLevel {
		levels[l.Level] = l.Count
	}
	if levels["Bachelor"] != 1 || levels["Not set"] != 1 || levels["Grade 12"] != 0 || len(levels) != 2 {
		t.Fatalf("levels = %v, want Bachelor:1 and Not set:1 (admin excluded)", levels)
	}
	if len(got.NewestStudents) != 2 {
		t.Fatalf("newest students = %d, want 2 (admin excluded)", len(got.NewestStudents))
	}
	kinds := map[string]bool{}
	for _, p := range got.PendingApprovals {
		kinds[p.Kind] = true
	}
	if !kinds["institution"] || !kinds["resource"] || len(got.RecentActivity) == 0 {
		t.Fatalf("approvals %v, activity %d", got.PendingApprovals, len(got.RecentActivity))
	}
}
