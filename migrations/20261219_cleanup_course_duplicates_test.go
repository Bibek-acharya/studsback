package migrations

import (
	"os"
	"strings"
	"testing"

	"studsphere/backend/internal/shared/config"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// cleanupTestDB opens TEST_DATABASE_DSN into a throwaway, empty schema, in the
// _pg_test.go convention: no build tag, skip when the DSN is unset, and the
// schema created and dropped by the test itself.
//
// It is kept separate from testDB in 20261219_add_ai_search_indexes_test.go
// because that helper installs pgvector fixtures this migration never uses.
func cleanupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set; the course cleanup migration test requires PostgreSQL")
	}
	// The migration logs through internal/shared/logger, which reads AppConfig.
	if config.AppConfig == nil {
		config.AppConfig = &config.Config{}
	}

	const schema = "migrations_cleanup_courses_test"
	db, err := gorm.Open(postgres.Open(dsn+" search_path="+schema), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("underlying sql.DB: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })

	if err := db.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error; err != nil {
		t.Fatalf("drop schema: %v", err)
	}
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE") })
	return db
}

func mustExec(t *testing.T, db *gorm.DB, sql string) {
	t.Helper()
	if err := db.Exec(sql).Error; err != nil {
		t.Fatalf("exec fixture: %v\n%s", err, sql)
	}
}

// TestCleanupCourseDuplicates is the Task 16 test intent: two near-duplicate
// BSc CSIT fixtures for the same college collapse into one course, whose fee
// range spans the originals and whose affiliation comes from the college's
// university.
func TestCleanupCourseDuplicates(t *testing.T) {
	t.Run("merges duplicates and normalizes their data", func(t *testing.T) {
		db := cleanupTestDB(t)
		mustExec(t, db, `
			CREATE TABLE universities (id bigserial PRIMARY KEY, name text NOT NULL);
			CREATE TABLE colleges (id bigserial PRIMARY KEY, university_id bigint, name text);
			CREATE TABLE courses (
				id bigserial PRIMARY KEY,
				title text NOT NULL,
				college_id bigint,
				affiliation text,
				est_fee text,
				govt_fee text,
				private_fee text,
				deleted_at timestamptz,
				created_at timestamptz DEFAULT now(),
				updated_at timestamptz DEFAULT now()
			);
			CREATE TABLE ads (id bigserial PRIMARY KEY, course_id bigint REFERENCES courses(id));
			CREATE TABLE bookmarks (id bigserial PRIMARY KEY, course_id bigint);

			INSERT INTO universities (id, name) VALUES (1, 'Tribhuvan University');
			INSERT INTO colleges (id, university_id, name) VALUES (10, 1, 'Some College');

			INSERT INTO courses (id, title, college_id, affiliation, est_fee, govt_fee, private_fee) VALUES
				(1, 'BSc CSIT', 10, '', 'NPR 3,00,000 - NPR 6,00,000 per year', 'NOT-STATED', 'NPR 8,50,000 - NPR 12,00,000'),
				(2, 'bsc csit', 10, NULL, 'NPR 10,00,000 - NPR 12,00,000', NULL, NULL);

			INSERT INTO ads (course_id) VALUES (2);
			INSERT INTO bookmarks (course_id) VALUES (2);
		`)

		if err := CleanupCourseDuplicates(db); err != nil {
			t.Fatalf("CleanupCourseDuplicates: %v", err)
		}

		var active int
		db.Raw(`SELECT count(*) FROM courses WHERE deleted_at IS NULL`).Scan(&active)
		if active != 1 {
			t.Fatalf("expected exactly one active course, got %d", active)
		}

		var survivor struct {
			ID          int64
			Affiliation string
			EstFee      string
			GovtFee     *string
		}
		db.Raw(`SELECT id, affiliation, est_fee, govt_fee FROM courses WHERE deleted_at IS NULL`).Scan(&survivor)
		if survivor.ID != 1 {
			t.Fatalf("expected the lowest id to survive, got %d", survivor.ID)
		}
		if survivor.Affiliation != "Tribhuvan University" {
			t.Fatalf("expected the college's university as affiliation, got %q", survivor.Affiliation)
		}
		if survivor.GovtFee != nil {
			t.Fatalf("expected NOT-STATED to become NULL, got %q", *survivor.GovtFee)
		}

		// The survivor's range spans both originals: min 300000, max 1200000,
		// with the misplaced commas fixed on the way.
		m := feeRangePattern.FindStringSubmatch(survivor.EstFee)
		if m == nil {
			t.Fatalf("est_fee is not a NPR range: %q", survivor.EstFee)
		}
		if got := strings.ReplaceAll(m[1], ",", ""); got != "300000" {
			t.Fatalf("fee min: got %s, want 300000 (%q)", got, survivor.EstFee)
		}
		if got := strings.ReplaceAll(m[2], ",", ""); got != "1200000" {
			t.Fatalf("fee max: got %s, want 1200000 (%q)", got, survivor.EstFee)
		}
		// The widened range replaces only the range; the suffix survives.
		if !strings.Contains(survivor.EstFee, "per year") {
			t.Fatalf("est_fee lost its surrounding text: %q", survivor.EstFee)
		}

		var adCourse, bookmarkCourse int64
		db.Raw(`SELECT course_id FROM ads`).Scan(&adCourse)
		db.Raw(`SELECT course_id FROM bookmarks`).Scan(&bookmarkCourse)
		if adCourse != 1 || bookmarkCourse != 1 {
			t.Fatalf("expected references repointed to 1, got ads=%d bookmarks=%d", adCourse, bookmarkCourse)
		}

		var deleted int
		db.Raw(`SELECT count(*) FROM courses WHERE id = 2 AND deleted_at IS NOT NULL`).Scan(&deleted)
		if deleted != 1 {
			t.Fatalf("expected the duplicate to be soft-deleted, got %d", deleted)
		}
	})

	t.Run("is idempotent", func(t *testing.T) {
		db := cleanupTestDB(t)
		mustExec(t, db, `
			CREATE TABLE universities (id bigserial PRIMARY KEY, name text NOT NULL);
			CREATE TABLE colleges (id bigserial PRIMARY KEY, university_id bigint, name text);
			CREATE TABLE courses (
				id bigserial PRIMARY KEY,
				title text NOT NULL,
				college_id bigint,
				affiliation text,
				est_fee text,
				govt_fee text,
				private_fee text,
				deleted_at timestamptz
			);
			INSERT INTO universities (id, name) VALUES (1, 'Tribhuvan University');
			INSERT INTO colleges (id, university_id, name) VALUES (10, 1, 'Some College');
			INSERT INTO courses (id, title, college_id, affiliation, est_fee) VALUES
				(1, 'BSc CSIT', 10, '', 'NPR 3,00,000 - NPR 6,00,000'),
				(2, 'bsc csit', 10, '', 'NPR 10,00,000 - NPR 12,00,000');
		`)

		if err := CleanupCourseDuplicates(db); err != nil {
			t.Fatalf("first run: %v", err)
		}
		var first string
		db.Raw(`SELECT est_fee FROM courses WHERE id = 1`).Scan(&first)

		if err := CleanupCourseDuplicates(db); err != nil {
			t.Fatalf("second run: %v", err)
		}
		var active int
		db.Raw(`SELECT count(*) FROM courses WHERE deleted_at IS NULL`).Scan(&active)
		if active != 1 {
			t.Fatalf("second run changed the course count: %d active", active)
		}
		var second string
		db.Raw(`SELECT est_fee FROM courses WHERE id = 1`).Scan(&second)
		if first != second {
			t.Fatalf("second run changed the fee: %q -> %q", first, second)
		}
	})

	t.Run("merges by title and reads affiliation from college offerings when courses has no college_id", func(t *testing.T) {
		db := cleanupTestDB(t)
		mustExec(t, db, `
			CREATE TABLE universities (id bigserial PRIMARY KEY, name text NOT NULL);
			CREATE TABLE college_university_courses (
				id bigserial PRIMARY KEY,
				college_id bigint,
				university_id bigint,
				course_id bigint,
				deleted_at timestamptz
			);
			CREATE TABLE courses (
				id bigserial PRIMARY KEY,
				title text NOT NULL,
				affiliation text,
				est_fee text,
				deleted_at timestamptz
			);
			INSERT INTO universities (id, name) VALUES (1, 'Tribhuvan University');
			INSERT INTO courses (id, title, affiliation) VALUES (1, 'BSc CSIT', ''), (2, 'BSC CSIT', NULL);
			INSERT INTO college_university_courses (college_id, university_id, course_id) VALUES (10, 1, 2);
		`)

		if err := CleanupCourseDuplicates(db); err != nil {
			t.Fatalf("CleanupCourseDuplicates: %v", err)
		}

		var active int
		db.Raw(`SELECT count(*) FROM courses WHERE deleted_at IS NULL`).Scan(&active)
		if active != 1 {
			t.Fatalf("expected exactly one active course, got %d", active)
		}
		var affiliation string
		db.Raw(`SELECT affiliation FROM courses WHERE deleted_at IS NULL`).Scan(&affiliation)
		if affiliation != "Tribhuvan University" {
			t.Fatalf("expected the offering's university, got %q", affiliation)
		}
	})
}

// The regex is asserted here as well so a typo in the migration's pattern is a
// test failure, not a silently unparsed fee.
func TestFeeRangePattern(t *testing.T) {
	for _, want := range []string{
		"NPR 3,00,000 - NPR 6,00,000",
		"NPR 300000 – NPR 1200000",
	} {
		if m := feeRangePattern.FindStringSubmatch(want); m == nil {
			t.Fatalf("pattern does not match %q", want)
		}
	}
}
