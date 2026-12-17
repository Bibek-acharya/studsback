//go:build coinsintegration

package coins

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestConfigWithoutForumPostStillPaysFive(t *testing.T) {
	settings := newFakeSettings()
	settings.values[EconomyConfigSettingKey] = `{"awards":{"resource_approved":80}}`
	cfg, err := NewConfigStore(settings).Load()
	if err != nil || cfg.Awards.ForumPost != 5 {
		t.Fatalf("forum_post = %d, err %v", cfg.Awards.ForumPost, err)
	}
}

func TestForumPostAward(t *testing.T) {
	db := openLedgerSchema(t)
	ledger := testLedger(t, db, nil)
	award := NewForumPostAward(ledger)
	// 10:00 in Kathmandu.
	now := time.Date(2026, 12, 17, 4, 15, 0, 0, time.UTC)
	award.now = func() time.Time { return now }
	grant := func(postID uint, want int64) {
		t.Helper()
		got, err := award.GrantForumPost(context.Background(), 7, postID)
		if err != nil || got != want {
			t.Fatalf("post %d: got %d err %v, want %d", postID, got, err, want)
		}
	}
	grant(1, 5)
	grant(1, 0)
	grant(2, 5)
	grant(3, 5)
	grant(4, 0)
	grant(2, 0)
	// 23:59 the same Kathmandu day.
	now = time.Date(2026, 12, 17, 18, 14, 0, 0, time.UTC)
	grant(5, 0)
	// 00:01 the next Kathmandu day, still 17 December in UTC.
	now = time.Date(2026, 12, 17, 18, 16, 0, 0, time.UTC)
	grant(6, 5)
	if got := userPosted(t, db, 7); got != 20 {
		t.Fatalf("balance %d, want 20", got)
	}
}

func TestForumPostAwardConcurrent(t *testing.T) {
	db := openLedgerSchema(t)
	award := NewForumPostAward(testLedger(t, db, nil))
	var wg sync.WaitGroup
	for i := 1; i <= 8; i++ {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			if _, err := award.GrantForumPost(context.Background(), 9, id); err != nil {
				t.Error(err)
			}
		}(uint(i))
	}
	wg.Wait()
	if got := userPosted(t, db, 9); got != 15 {
		t.Fatalf("balance %d, want 15", got)
	}
}

func TestForumPostAwardDisabledByZero(t *testing.T) {
	cfg := DefaultEconomyConfig()
	cfg.Awards.ForumPost = 0
	encoded, _ := json.Marshal(cfg)
	settings := newFakeSettings()
	settings.values[EconomyConfigSettingKey] = string(encoded)
	award := NewForumPostAward(NewLedger(nil, NewConfigStore(settings)))
	got, err := award.GrantForumPost(context.Background(), 7, 1)
	if err != nil || got != 0 {
		t.Fatalf("got %d err %v", got, err)
	}
}
