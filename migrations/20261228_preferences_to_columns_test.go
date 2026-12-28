package migrations

import (
	"reflect"
	"testing"

	"studsphere/backend/internal/auth"
	"studsphere/backend/internal/shared/config"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestMovePreferencesToColumns(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		if config.AppConfig == nil {
			config.AppConfig = &config.Config{}
		}
		db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		testMovePreferences(t, db, "TEXT")
	})
	t.Run("postgres", func(t *testing.T) { testMovePreferences(t, cleanupTestDB(t), "JSONB") })
}

func testMovePreferences(t *testing.T, db *gorm.DB, jsonType string) {
	exec := func(sql string, args ...interface{}) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	migrate := func() {
		t.Helper()
		if err := db.AutoMigrate(&auth.User{}); err != nil {
			t.Fatal(err)
		}
		if err := MovePreferencesToColumns(db); err != nil {
			t.Fatal(err)
		}
	}
	load := func(id uint) *auth.User {
		t.Helper()
		var u auth.User
		if err := db.Unscoped().First(&u, id).Error; err != nil {
			t.Fatal(err)
		}
		return &u
	}

	migrate() // a new database has nothing to move
	exec(`ALTER TABLE users ADD COLUMN preferences ` + jsonType)
	insert := `INSERT INTO users (id, email, first_name, last_name, preferences) VALUES (?, ?, 'A', 'B', ?)`
	exec(insert, 1, "a@example.com", `{"role":"student","preference_flow":"onboarding","onboarding_completed":true,"completed_at":"2026-12-01T00:00:00Z",
		"preferences":{"current_status":"see","goals":["Find a job","Study abroad"],"funding_sources":[],"target_exams":"IOE","budget_range":500000,"unknown_key":"x"}}`)
	exec(insert, 2, "b@example.com", `null`)
	exec(insert, 3, "c@example.com", `"not an object"`)

	migrate()
	p := load(1).Preferences
	if p == nil || !p.OnboardingCompleted || p.CompletedAt == nil || p.Role != "student" || p.PreferenceFlow != "onboarding" {
		t.Fatalf("moved preferences = %+v", p)
	}
	a := p.Preferences
	if a.CurrentStatus != "see" || a.BudgetRange != "500000" || len(a.FundingSources) != 0 ||
		!reflect.DeepEqual([]string(a.Goals), []string{"Find a job", "Study abroad"}) ||
		!reflect.DeepEqual([]string(a.TargetExams), []string{"IOE"}) {
		t.Errorf("moved answers = %+v", a)
	}
	for _, id := range []uint{2, 3} {
		if p := load(id).Preferences; p != nil && p.OnboardingCompleted {
			t.Errorf("user %d = %+v, want nothing moved", id, p)
		}
	}

	// A later boot must not bring the old answers back.
	exec(`UPDATE users SET pref_current_status = 'bachelor' WHERE id = 1`)
	migrate()
	if got := load(1).Preferences.Preferences.CurrentStatus; got != "bachelor" {
		t.Errorf("current_status after a second run = %q, want the newer answer", got)
	}
}
