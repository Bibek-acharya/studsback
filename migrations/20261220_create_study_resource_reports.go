package migrations

import (
	"studsphere/backend/internal/shared/logger"

	"gorm.io/gorm"
)

// CreateStudyResourceReports adds the table behind "Report this document".
// One row per (resource, reporter): reporting again updates the first report.
// Idempotent.
func CreateStudyResourceReports(db *gorm.DB) error {
	if err := db.Exec(`
		CREATE TABLE IF NOT EXISTS study_resource_reports (
			id          BIGSERIAL PRIMARY KEY,
			resource_id BIGINT NOT NULL,
			user_id     BIGINT NOT NULL,
			reason      VARCHAR(60) NOT NULL,
			details     VARCHAR(300) NOT NULL DEFAULT '',
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT uq_study_resource_reports UNIQUE (resource_id, user_id)
		)
	`).Error; err != nil {
		return err
	}
	if err := db.Exec(`ALTER TABLE study_resource_reports ADD COLUMN IF NOT EXISTS reviewed_at TIMESTAMPTZ`).Error; err != nil {
		return err
	}
	logger.Info("Study resource reports migration completed")
	return nil
}
