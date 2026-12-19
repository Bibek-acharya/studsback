// migrations/20261219_add_ai_search_indexes.go
//
// The indexes the two halves of internal/ai's retrieval actually scan.
//
// vectorSearch orders every embedded table by cosine distance
// (`embedding <=> $1`), and without an HNSW index that is a sequential scan
// plus a sort over the whole table for each of the eleven queries, on every
// chat turn. keywordSearch filters with `%term%` LIKE, which a btree cannot
// serve at all; pg_trgm's GIN index is the one that can.
//
// Everything here is best-effort on purpose. A table may not exist yet, pgvector
// may not be installed, and a role may lack CREATE on the schema. Each of those
// costs one index, not the boot: the statements run one by one through a
// tolerant executor that logs and continues. That also makes the migration
// safe to run on every start, which it is. It runs after initVectorSearch, so
// the embedding columns exist on a fresh database.

package migrations

import (
	"fmt"

	"studsphere/backend/internal/shared/config"
	"studsphere/backend/internal/shared/logger"

	"gorm.io/gorm"
)

// aiEmbeddedTables are the tables internal/ai vector-searches, i.e. the ones
// with an `embedding` column written by internal/embedding.
var aiEmbeddedTables = []string{
	"colleges", "courses", "scholarships", "exams", "news", "events",
	"blogs", "site_pages", "institution_users", "universities", "institution_entrances",
}

// aiKeywordIndexes are the columns internal/ai keyword-searches with a leading-
// wildcard LIKE, paired with the EXACT expression the query filters on.
//
// The expression has to match, not just the column: keywordSearch writes
// `LOWER(COALESCE(col,”)) LIKE LOWER(?)`, and Postgres only uses an expression
// index when it can match the predicate's expression tree. An index on the bare
// column would never be chosen. site_pages is the one table whose query does not
// coalesce (`LOWER(title)`, `LOWER(content)`), so its entries say exactly that.
var aiKeywordIndexes = []struct{ table, column, expression string }{
	{"colleges", "name", "lower(coalesce(name,''))"},
	{"colleges", "description", "lower(coalesce(description,''))"},
	{"colleges", "location", "lower(coalesce(location,''))"},
	{"institution_users", "institution_name", "lower(coalesce(institution_name,''))"},
	{"institution_users", "about", "lower(coalesce(about,''))"},
	{"courses", "title", "lower(coalesce(title,''))"},
	{"courses", "description", "lower(coalesce(description,''))"},
	{"courses", "field", "lower(coalesce(field,''))"},
	{"scholarships", "title", "lower(coalesce(title,''))"},
	{"scholarships", "description", "lower(coalesce(description,''))"},
	{"scholarships", "provider", "lower(coalesce(provider,''))"},
	{"exams", "title", "lower(coalesce(title,''))"},
	{"exams", "description", "lower(coalesce(description,''))"},
	{"site_pages", "title", "lower(title)"},
	{"site_pages", "content", "lower(content)"},
	{"news", "title", "lower(coalesce(title,''))"},
	{"news", "excerpt", "lower(coalesce(excerpt,''))"},
	{"news", "content", "lower(coalesce(content,''))"},
	{"events", "title", "lower(coalesce(title,''))"},
	{"events", "description", "lower(coalesce(description,''))"},
	{"institution_entrances", "title", "lower(coalesce(title,''))"},
	{"institution_entrances", "description", "lower(coalesce(description,''))"},
	{"institution_entrances", "program", "lower(coalesce(program,''))"},
	{"blogs", "title", "lower(coalesce(title,''))"},
	{"blogs", "excerpt", "lower(coalesce(excerpt,''))"},
	{"blogs", "content", "lower(coalesce(content,''))"},
}

// AddAISearchIndexes installs the pgvector HNSW and pg_trgm GIN indexes used by
// AI retrieval.
//
// Idempotent: every statement is CREATE ... IF NOT EXISTS, and every failure is
// logged and skipped rather than returned. The only error is a missing handle,
// which is a wiring mistake rather than a database condition.
func AddAISearchIndexes(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("migrations: no database handle")
	}
	if config.IsSQLite {
		logger.Info("SQLite detected, skipping AI search indexes")
		return nil
	}

	// exec is the tolerant executor. The error is kept in the message because it
	// is the only diagnosis an operator gets: a missing pgvector says so, and so
	// does a permission error.
	exec := func(what, statement string) {
		if err := db.Exec(statement).Error; err != nil {
			logger.Warn(fmt.Sprintf("ai indexes: skipping %s: %v", what, err))
		}
	}

	// pg_trgm provides gin_trgm_ops for the keyword indexes below. Tolerated like
	// the rest: without it those indexes are skipped, with it they are created.
	exec("pg_trgm extension", "CREATE EXTENSION IF NOT EXISTS pg_trgm")

	// HNSW, cosine distance: the operator class must match `<=>`, which is what
	// vectorSearch orders by. A mismatch would silently leave the index unused.
	for _, table := range aiEmbeddedTables {
		exec("hnsw index on "+table, fmt.Sprintf(
			"CREATE INDEX IF NOT EXISTS idx_%s_embedding_hnsw ON %s USING hnsw (embedding vector_cosine_ops)",
			table, table))
	}

	for _, ix := range aiKeywordIndexes {
		exec("trigram index on "+ix.table+"."+ix.column, fmt.Sprintf(
			"CREATE INDEX IF NOT EXISTS idx_%s_%s_trgm ON %s USING gin (%s gin_trgm_ops)",
			ix.table, ix.column, ix.table, ix.expression))
	}

	return nil
}
