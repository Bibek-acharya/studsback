package institution

import (
	"testing"
	"time"
)

func TestOverviewQueriesCountOnlyThisCollege(t *testing.T) {
	db := setupServiceTestDB(t)
	if err := db.AutoMigrate(&InstitutionEntrance{}, &InstitutionCounsellingSession{}, &InstitutionEvent{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	if err := db.Exec(`CREATE TABLE admissions (id integer primary key, college_id integer, program_name text, status text, deleted_at datetime)`).Error; err != nil {
		t.Fatalf("create admissions: %v", err)
	}
	for _, row := range [][]any{
		{1, 1, "BSc CSIT", "pending"},
		{2, 1, "BSc CSIT", "approved"},
		{3, 1, "BBA", "pending"},
		{4, 2, "BBA", "pending"}, // other college
	} {
		db.Exec(`INSERT INTO admissions (id, college_id, program_name, status) VALUES (?, ?, ?, ?)`, row...)
	}
	repo := NewRepository(db)

	pipeline, err := repo.AdmissionPipeline(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(pipeline) != 2 || pipeline[0].Stage != "pending" || pipeline[0].Count != 2 {
		t.Fatalf("pipeline = %+v", pipeline)
	}

	top, err := repo.TopAppliedPrograms(1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 2 || top[0].Program != "BSc CSIT" || top[0].Count != 2 {
		t.Fatalf("top = %+v", top)
	}

	pending, err := repo.CountAdmissionsByStatus(1, "pending", "under_review")
	if err != nil || pending != 2 {
		t.Fatalf("pending = %d, err %v", pending, err)
	}

	now := time.Now()
	db.Create(&InstitutionEntrance{InstitutionID: 7, Title: "Entrance B", Date: now.Add(48 * time.Hour)})
	db.Create(&InstitutionEntrance{InstitutionID: 7, Title: "Entrance A", Date: now.Add(24 * time.Hour)})
	db.Create(&InstitutionEntrance{InstitutionID: 7, Title: "Past", Date: now.Add(-24 * time.Hour)})
	db.Create(&InstitutionEntrance{InstitutionID: 8, Title: "Other", Date: now.Add(time.Hour)})
	db.Create(&InstitutionCounsellingSession{InstitutionID: 7, Title: "Session", ScheduledAt: now.Add(36 * time.Hour), Status: "scheduled"})

	items, err := repo.UpcomingForInstitution(7, now, 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].Title != "Entrance A" || items[1].Title != "Session" || items[2].Title != "Entrance B" {
		t.Fatalf("upcoming = %+v", items)
	}
}
