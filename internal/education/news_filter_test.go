package education

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestFindNewsFilteredByFilterLabel(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	if err := db.AutoMigrate(&News{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	for _, c := range []string{"exam", "Event", "academic", "others", "misc"} {
		if err := db.Create(&News{Title: c, Slug: c, Category: c}).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	repo := NewRepository(db)
	for label, want := range map[string]int64{"Exams": 1, "Events": 1, "Admission": 1, "Others": 2, "News": 0, "exam": 1} {
		_, total, err := repo.FindNewsFiltered(1, 10, label, "", "newest", nil)
		if err != nil || total != want {
			t.Errorf("%s: total = %d, err = %v, want %d", label, total, err, want)
		}
	}
}

func TestDraftNewsStaysHidden(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	if err := db.AutoMigrate(&News{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	repo := NewRepository(db)
	draft := News{Title: "Draft", Slug: "draft", Category: "exam"}
	if err := repo.CreateNews(&draft); err != nil {
		t.Fatalf("create: %v", err)
	}

	if draft.Published {
		t.Error("draft reported as published")
	}
	if _, total, _ := repo.FindNewsFiltered(1, 10, "", "", "newest", nil); total != 0 {
		t.Errorf("list total = %d, want 0", total)
	}
	if counts, _ := repo.GetNewsFilterCounts(); counts.Total != 0 {
		t.Errorf("count = %d, want 0", counts.Total)
	}
	if _, err := repo.FindNewsByID("1"); err == nil {
		t.Error("draft readable by id")
	}
	if _, err := repo.FindNewsBySlug("draft"); err == nil {
		t.Error("draft readable by slug")
	}
}
