// migrations/20261219_create_ai_feedback.go
//
// The ai_feedback table behind POST /api/v1/ai/feedback: one row per thumbs
// rating on an AI answer, so a bad answer can be reviewed from its stored
// question and text rather than from a log line alone.
//
// AutoMigrate from the model rather than hand-written SQL, so the column types
// stay in step with internal/ai.Feedback. It is idempotent and runs on every
// boot; an existing table is left untouched.

package migrations

import (
	"fmt"

	"studsphere/backend/internal/ai"

	"gorm.io/gorm"
)

// CreateAIFeedback creates the ai_feedback table if it does not exist.
func CreateAIFeedback(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("migrations: no database handle")
	}
	return db.AutoMigrate(&ai.Feedback{})
}
