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

// testDB opens the Postgres named by TEST_DATABASE_DSN into a throwaway schema,
// in the _pg_test.go convention of the other modules: no tag, skip when the DSN
// is unset, own schema created and dropped by the test.
//
// The colleges fixture carries both columns the migration indexes, so the
// assertion below proves a real HNSW index and not just an error that was
// swallowed by the tolerant executor.
func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set; the AI search index migration test requires PostgreSQL")
	}
	// The migration logs through internal/shared/logger, which reads AppConfig.
	if config.AppConfig == nil {
		config.AppConfig = &config.Config{}
	}

	const schema = "migrations_ai_indexes_test"
	db, err := gorm.Open(postgres.Open(dsn+" search_path="+schema+",public"), &gorm.Config{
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

	// Without pgvector the HNSW index cannot exist and the assertion would only
	// be testing the skip path, so say why the test does not run instead.
	if err := db.Exec("CREATE EXTENSION IF NOT EXISTS vector").Error; err != nil {
		t.Skipf("pgvector is not available on TEST_DATABASE_DSN: %v", err)
	}
	if err := db.Exec(`CREATE TABLE colleges (
		id bigserial PRIMARY KEY,
		name text,
		embedding vector(4)
	)`).Error; err != nil {
		t.Fatalf("create colleges fixture: %v", err)
	}
	return db
}

func TestAddAISearchIndexesIsIdempotent(t *testing.T) {
	db := testDB(t)
	if err := AddAISearchIndexes(db); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if err := AddAISearchIndexes(db); err != nil {
		t.Fatalf("second run: %v", err)
	}
	var n int
	db.Raw(`SELECT count(*) FROM pg_indexes WHERE indexname = 'idx_colleges_embedding_hnsw'`).Scan(&n)
	if n != 1 {
		t.Fatalf("expected the HNSW index once, got %d", n)
	}

	// The trigram index must exist once after two runs AND be on the expression
	// the query filters on: an index on the bare column would be dead weight.
	db.Raw(`SELECT count(*) FROM pg_indexes WHERE indexname = 'idx_colleges_name_trgm'`).Scan(&n)
	if n != 1 {
		t.Fatalf("expected the trigram index once, got %d", n)
	}
	var def string
	db.Raw(`SELECT indexdef FROM pg_indexes WHERE indexname = 'idx_colleges_name_trgm'`).Scan(&def)
	if !strings.Contains(def, "lower(COALESCE") {
		t.Fatalf("idx_colleges_name_trgm does not index lower(coalesce(...)): %s", def)
	}
}
