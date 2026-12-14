package institution

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm/clause"
)

// ProfileView is one visitor looking at an institution's public profile on one
// day. Visitors are stored as a one-way hash, never as an address, and the
// unique index means refreshing the page or coming back the same day counts
// once.
type ProfileView struct {
	ID            uint      `gorm:"primarykey"`
	CreatedAt     time.Time `gorm:"index"`
	InstitutionID uint      `gorm:"not null;uniqueIndex:idx_profile_view_visitor_day"`
	VisitorHash   string    `gorm:"size:64;not null;uniqueIndex:idx_profile_view_visitor_day"`
	ViewedOn      string    `gorm:"size:10;not null;uniqueIndex:idx_profile_view_visitor_day"`
}

// ProfileViewTrend is this week's views and the week before, for the "+12%"
// style comparison on the dashboard.
type ProfileViewTrend struct {
	ThisWeek int64 `json:"profile_views_week"`
	LastWeek int64 `json:"profile_views_prev_week"`
}

var botMarkers = []string{"bot", "crawler", "spider", "slurp", "preview", "headless", "curl/", "wget/"}

// IsLikelyBot filters out crawlers and link previews so they do not inflate the
// count. It is a heuristic, not a security control.
func IsLikelyBot(userAgent string) bool {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	if ua == "" {
		return true
	}
	for _, m := range botMarkers {
		if strings.Contains(ua, m) {
			return true
		}
	}
	return false
}

// VisitorHash derives the per-institution, per-day visitor key. Including the
// institution and the day means the hash cannot be used to follow a person
// across profiles or across days.
func VisitorHash(ip, userAgent string, institutionID uint, day string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{ip, userAgent, day, strconv.FormatUint(uint64(institutionID), 10)}, "|")))
	return hex.EncodeToString(sum[:])
}

// RecordProfileView stores a view unless this visitor already counted today.
func (r *Repository) RecordProfileView(instID uint, visitorHash string, at time.Time) error {
	return r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&ProfileView{
		InstitutionID: instID,
		VisitorHash:   visitorHash,
		ViewedOn:      at.Format("2006-01-02"),
		CreatedAt:     at,
	}).Error
}

func (r *Repository) countProfileViews(instID uint, from, to time.Time) (int64, error) {
	var n int64
	err := r.db.Model(&ProfileView{}).
		Where("institution_id = ? AND created_at >= ? AND created_at < ?", instID, from, to).
		Count(&n).Error
	return n, err
}

// ProfileViewTrend counts the last 7 days and the 7 days before that.
func (r *Repository) ProfileViewTrend(instID uint, now time.Time) (ProfileViewTrend, error) {
	week := 7 * 24 * time.Hour
	this, err := r.countProfileViews(instID, now.Add(-week), now.Add(time.Second))
	if err != nil {
		return ProfileViewTrend{}, err
	}
	prev, err := r.countProfileViews(instID, now.Add(-2*week), now.Add(-week))
	if err != nil {
		return ProfileViewTrend{}, err
	}
	return ProfileViewTrend{ThisWeek: this, LastWeek: prev}, nil
}
