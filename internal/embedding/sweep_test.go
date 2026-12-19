package embedding

import (
	"testing"

	"studsphere/backend/internal/shared/config"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func sweepDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE courses (id integer primary key, title text, embedding text, embedded_at datetime, updated_at datetime, deleted_at datetime)`).Error; err != nil {
		t.Fatal(err)
	}
	// 1 live+fresh, 2 deleted with vector, 3 live but edited after embedding,
	// 4 live and never embedded, 5 deleted and already clear.
	if err := db.Exec(`INSERT INTO courses (id, title, embedding, embedded_at, updated_at, deleted_at) VALUES
		(1, 'fresh',   'v', '2026-12-02', '2026-12-01', NULL),
		(2, 'deleted', 'v', '2026-12-02', '2026-12-01', '2026-12-03'),
		(3, 'edited',  'v', '2026-12-01', '2026-12-02', NULL),
		(4, 'new',     NULL, NULL,        '2026-12-01', NULL),
		(5, 'gone',    NULL, NULL,        '2026-12-01', '2026-12-03')`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

// A soft-deleted row must lose its vector, and a live row that was edited (by
// raw SQL or a map update the GORM hook cannot see) or never embedded must be
// queued for a fresh embedding.
func TestSweepTableClearsDeletedAndQueuesStale(t *testing.T) {
	prev := config.AppConfig
	config.AppConfig = &config.Config{EmbeddingEnabled: true}
	defer func() { config.AppConfig = prev }()
	resetQueue()
	defer resetQueue()
	db := sweepDB(t)

	cleared, queuedN := sweepTable(db, "courses", 50)

	if cleared != 1 {
		t.Errorf("cleared = %d, want 1 (only the deleted row that still had a vector)", cleared)
	}
	var emb *string
	db.Raw(`SELECT embedding FROM courses WHERE id = 2`).Scan(&emb)
	if emb != nil {
		t.Errorf("deleted course 2 still has an embedding: %q", *emb)
	}
	if queuedN != 2 {
		t.Errorf("queued = %d, want 2 (edited 3 and never-embedded 4)", queuedN)
	}
	for _, k := range []string{"courses:3", "courses:4"} {
		if _, ok := queued.Load(k); !ok {
			t.Errorf("%s was not queued", k)
		}
	}
	for _, k := range []string{"courses:1", "courses:2", "courses:5"} {
		if _, ok := queued.Load(k); ok {
			t.Errorf("%s must not be queued", k)
		}
	}
}
