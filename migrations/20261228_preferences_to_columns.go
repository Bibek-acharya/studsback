// migrations/20261228_preferences_to_columns.go
//
// Copies students' preferences out of the users.preferences JSON column into the
// pref_* columns AutoMigrate creates from studentprefs.Preferences.
//
// The old column is left in place as a backup, and nothing reads it any more.
// Rows are copied once: pref_role is NULL until then and never NULL afterwards,
// so later boots cannot overwrite newer answers with the old JSON.
package migrations

import (
	"encoding/json"
	"fmt"
	"time"

	"studsphere/backend/internal/shared/logger"
	"studsphere/backend/internal/studentprefs"

	"gorm.io/gorm"
)

func MovePreferencesToColumns(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("migrations: no database handle")
	}
	// A database created after the change never had the JSON column.
	if !db.Migrator().HasColumn("users", "preferences") {
		return nil
	}

	type row struct {
		ID  uint
		Raw string
	}
	lastID := uint(0)
	for {
		var rows []row
		if err := db.Raw(`SELECT id, CAST(preferences AS TEXT) AS raw FROM users
			WHERE id > ? AND pref_role IS NULL AND preferences IS NOT NULL AND CAST(preferences AS TEXT) <> 'null'
			ORDER BY id LIMIT 500`, lastID).Scan(&rows).Error; err != nil {
			return fmt.Errorf("migrations: read users.preferences: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		for _, r := range rows {
			lastID = r.ID
			var old struct {
				Role                string                 `json:"role"`
				PreferenceFlow      string                 `json:"preference_flow"`
				Preferences         map[string]interface{} `json:"preferences"`
				CompletedAt         *time.Time             `json:"completed_at"`
				OnboardingCompleted bool                   `json:"onboarding_completed"`
			}
			if err := json.Unmarshal([]byte(r.Raw), &old); err != nil {
				logger.Warn("Preferences left in the old JSON column: not in the expected shape", "user_id", r.ID, "error", err)
				continue
			}
			prefs := &studentprefs.Preferences{
				Role:                old.Role,
				PreferenceFlow:      old.PreferenceFlow,
				CompletedAt:         old.CompletedAt,
				OnboardingCompleted: old.OnboardingCompleted,
			}
			if unknown := prefs.Preferences.Merge(old.Preferences); len(unknown) > 0 {
				logger.Warn("Preferences with no column stay only in the old JSON column", "user_id", r.ID, "keys", unknown)
			}
			if err := studentprefs.Save(db, r.ID, prefs); err != nil {
				return fmt.Errorf("migrations: move preferences of user %d: %w", r.ID, err)
			}
		}
	}
}
