package embedding

import (
	"fmt"
	"log"
	"time"

	"studsphere/backend/internal/shared/config"

	"gorm.io/gorm"
)

const (
	sweepInterval = 10 * time.Minute
	sweepBatch    = 50
)

var sweepOnce = make(chan struct{}, 1)

// StartSweeper keeps embeddings in step with the data without anyone pressing
// "reindex". The GORM hook only sees struct saves; map updates, raw SQL, admin
// tools and soft deletes bypass it, so every few minutes this clears the vectors
// of deleted rows and re-queues rows that changed or were never embedded.
func StartSweeper() {
	select {
	case sweepOnce <- struct{}{}:
	default:
		return
	}
	go func() {
		for {
			time.Sleep(sweepInterval)
			sweepAll()
		}
	}()
}

func sweepAll() {
	db := config.GetDB()
	if db == nil || !IsEnabled() {
		return
	}
	for _, table := range embeddingTablesList {
		if !hasEmbeddingColumn(db, table) {
			continue
		}
		cleared, queuedN := sweepTable(db, table, sweepBatch)
		if cleared > 0 || queuedN > 0 {
			log.Printf("Embedding sweep: %s cleared %d deleted, queued %d stale", table, cleared, queuedN)
		}
	}
}

// sweepTable drops the vector of every soft-deleted row (so deleted data can
// never be matched, whatever a query forgets to filter) and queues up to limit
// live rows whose embedding is missing or older than their last edit, skipping
// rows still waiting out a recent failure.
func sweepTable(db *gorm.DB, table string, limit int) (cleared, queuedN int) {
	res := db.Exec(fmt.Sprintf("UPDATE %s SET embedding = NULL, embedded_at = NULL WHERE deleted_at IS NOT NULL AND embedding IS NOT NULL", table))
	if res.Error != nil {
		log.Printf("Embedding sweep: clearing deleted %s failed: %v", table, res.Error)
	} else {
		cleared = int(res.RowsAffected)
	}
	var ids []uint
	if err := db.Table(table).
		Where("deleted_at IS NULL AND (embedding IS NULL OR embedded_at IS NULL OR embedded_at < updated_at)").
		Order("id").Pluck("id", &ids).Error; err != nil {
		log.Printf("Embedding sweep: listing stale %s failed: %v", table, err)
		return cleared, 0
	}
	now := time.Now()
	for _, id := range ids {
		if queuedN == limit {
			break
		}
		if inBackoff(fmt.Sprintf("%s:%v", table, id), now) {
			continue
		}
		EnqueueUpdate(table, id)
		queuedN++
	}
	return cleared, queuedN
}
