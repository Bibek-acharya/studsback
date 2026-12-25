package institution

import (
	"slices"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestGetSponsoredInstitutionsOnlySponsoredWithActivePrograms(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	if err := db.AutoMigrate(&InstitutionUser{}, &InstitutionProgram{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	uni := uint(1)
	sponsored := InstitutionUser{InstitutionName: "A", Email: "a@x.test", UniversityID: &uni, IsSponsored: true, Status: "approved"}
	other := InstitutionUser{InstitutionName: "B", Email: "b@x.test", UniversityID: &uni, Status: "approved"}
	for _, v := range []any{&sponsored, &other} {
		if err := db.Create(v).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	// Raw insert: sqlite cannot scan back the model's array column after Create.
	err = db.Exec("INSERT INTO institution_programs (name, institution_id, global_course_id, status) VALUES ('BBA', ?, 1, 'active'), ('Old', ?, 2, 'inactive')", sponsored.ID, sponsored.ID).Error
	if err != nil {
		t.Fatalf("seed programs: %v", err)
	}

	got, err := (&Service{repo: NewRepository(db)}).GetSponsoredInstitutions(uni)
	if err != nil || len(got) != 1 || got[0].InstitutionName != "A" || !slices.Equal(got[0].Programs, []string{"BBA"}) {
		t.Fatalf("got %+v, err %v", got, err)
	}
}
