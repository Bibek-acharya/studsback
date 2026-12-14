package institution

import (
	"testing"
	"time"
)

func TestProfileViewsCountOncePerVisitorPerDay(t *testing.T) {
	db := setupServiceTestDB(t)
	if err := db.AutoMigrate(&ProfileView{}); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	now := time.Now()

	a := VisitorHash("1.1.1.1", "Mozilla", 5, now.Format("2006-01-02"))
	b := VisitorHash("2.2.2.2", "Mozilla", 5, now.Format("2006-01-02"))
	for _, h := range []string{a, a, a, b} { // refreshes do not count
		if err := repo.RecordProfileView(5, h, now); err != nil {
			t.Fatal(err)
		}
	}
	_ = repo.RecordProfileView(5, "old", now.Add(-20*24*time.Hour))           // older than two weeks
	_ = repo.RecordProfileView(5, "prev", now.Add(-9*24*time.Hour+time.Hour)) // last week
	_ = repo.RecordProfileView(6, a, now)                                     // other institution

	got, err := repo.ProfileViewTrend(5, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.ThisWeek != 2 {
		t.Fatalf("this week = %d, want 2", got.ThisWeek)
	}
	if got.LastWeek != 1 {
		t.Fatalf("last week = %d, want 1", got.LastWeek)
	}
	if VisitorHash("1.1.1.1", "Mozilla", 5, "2026-01-01") == VisitorHash("1.1.1.1", "Mozilla", 6, "2026-01-01") {
		t.Fatal("hash must differ per institution")
	}
}

func TestIsLikelyBot(t *testing.T) {
	for ua, want := range map[string]bool{
		"":                                 true,
		"Googlebot/2.1":                    true,
		"curl/8.0":                         true,
		"Mozilla/5.0 (X11; Linux) Firefox": false,
	} {
		if IsLikelyBot(ua) != want {
			t.Errorf("IsLikelyBot(%q) != %v", ua, want)
		}
	}
}
