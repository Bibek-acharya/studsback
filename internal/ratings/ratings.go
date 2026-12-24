// Package ratings holds star ratings and written reviews for study resources and
// mock tests.
//
// One table serves both targets, keyed by (target_type, target_id, user_id), so a
// student has at most one review per item and re-submitting edits it. The list
// pages never join this table: each target row carries a denormalised
// rating_avg / rating_count that Upsert and Delete recompute in the same
// transaction, which is what makes "minimum rating" and "highest rated" a plain
// column filter and sort.
package ratings

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Target types. They double as the target table's identity, so they are never
// taken from the client.
const (
	TargetResource = "resource"
	TargetMockTest = "mock_test"
)

const MaxBodyRunes = 300

// PositiveTags are offered for 4-5 stars and NegativeTags for 1-3, matching the
// design's "What did you like?" / "What could be better?" prompts.
var (
	PositiveTags = []string{"Clear explanations", "Well organised", "Exam-focused", "Easy to read", "Good examples"}
	NegativeTags = []string{"Missing topics", "Hard to read", "Has errors", "Outdated", "Too short"}
)

var (
	ErrInvalidStars = errors.New("rating must be between 1 and 5 stars")
	ErrInvalidTag   = errors.New("unknown review tag")
	ErrBodyTooLong  = errors.New("review must be 300 characters or fewer")
	ErrNotFound     = errors.New("item not found")
	ErrOwnItem      = errors.New("you cannot review your own upload")
	ErrNoReview     = errors.New("review not found")
)

// Review is one student's rating of one item.
type Review struct {
	ID         uint   `gorm:"primarykey" json:"id"`
	TargetType string `gorm:"type:varchar(20);not null;uniqueIndex:idx_review_target_user,priority:1;index:idx_review_target,priority:1" json:"-"`
	TargetID   uint   `gorm:"not null;uniqueIndex:idx_review_target_user,priority:2;index:idx_review_target,priority:2" json:"-"`
	UserID     uint   `gorm:"not null;uniqueIndex:idx_review_target_user,priority:3" json:"-"`
	Stars      int    `gorm:"not null" json:"stars"`
	// Tags is a JSON array of strings from the closed lists above.
	Tags      string    `gorm:"type:text;not null;default:'[]'" json:"-"`
	Body      string    `gorm:"type:text;not null;default:''" json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Review) TableName() string { return "item_reviews" }

// Input is a validated submission.
type Input struct {
	Stars int
	Tags  []string
	Body  string
}

// Clean validates and normalises a submission.
func Clean(stars int, tags []string, body string) (Input, error) {
	if stars < 1 || stars > 5 {
		return Input{}, ErrInvalidStars
	}
	body = strings.TrimSpace(body)
	if utf8.RuneCountInString(body) > MaxBodyRunes {
		return Input{}, ErrBodyTooLong
	}
	allowed := PositiveTags
	if stars <= 3 {
		allowed = NegativeTags
	}
	seen := map[string]bool{}
	clean := []string{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		ok := false
		for _, a := range allowed {
			if strings.EqualFold(a, tag) {
				tag, ok = a, true
				break
			}
		}
		if !ok {
			return Input{}, ErrInvalidTag
		}
		if !seen[tag] {
			seen[tag] = true
			clean = append(clean, tag)
		}
	}
	return Input{Stars: stars, Tags: clean, Body: body}, nil
}

// targetTable names the table that carries the denormalised score.
func targetTable(targetType string) (string, bool) {
	switch targetType {
	case TargetResource:
		return "study_resources", true
	case TargetMockTest:
		return "mock_tests", true
	}
	return "", false
}

// Repository reads and writes reviews.
type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

// Summary is the aggregate shown above the review list.
type Summary struct {
	Average float64 `json:"average"`
	Count   int     `json:"count"`
	// Distribution[0] is the count of 5-star reviews, [4] of 1-star.
	Distribution [5]int `json:"distribution"`
}

// Entry is one review as listed.
type Entry struct {
	ID        uint      `json:"id"`
	Stars     int       `json:"stars"`
	Tags      []string  `json:"tags"`
	Body      string    `json:"body"`
	Author    string    `json:"author"`
	UserID    uint      `json:"user_id"` // for the verified tick
	CreatedAt time.Time `json:"created_at"`
	Mine      bool      `json:"mine"`
}

// Eligible reports whether the item can be reviewed by the user: it must exist,
// be published, and not be the user's own upload.
func (r *Repository) Eligible(targetType string, id, userID uint) error {
	table, ok := targetTable(targetType)
	if !ok {
		return ErrNotFound
	}
	var row struct {
		IsPublished bool
		Owner       uint
	}
	owner := "uploaded_by"
	if targetType == TargetMockTest {
		owner = "created_by"
	}
	err := r.db.Table(table).
		Select("is_published, "+owner+" AS owner").
		Where("id = ? AND deleted_at IS NULL", id).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !row.IsPublished) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if userID != 0 && row.Owner == userID && targetType == TargetResource {
		return ErrOwnItem
	}
	return nil
}

// Upsert writes the user's review and refreshes the item's score atomically.
func (r *Repository) Upsert(targetType string, id, userID uint, in Input) (*Review, error) {
	tags, _ := json.Marshal(in.Tags)
	review := Review{
		TargetType: targetType, TargetID: id, UserID: userID,
		Stars: in.Stars, Tags: string(tags), Body: in.Body,
	}
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "target_type"}, {Name: "target_id"}, {Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"stars", "tags", "body", "updated_at"}),
		}).Create(&review).Error; err != nil {
			return err
		}
		return refresh(tx, targetType, id)
	})
	if err != nil {
		return nil, err
	}
	return &review, nil
}

// Delete removes the user's review.
func (r *Repository) Delete(targetType string, id, userID uint) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("target_type = ? AND target_id = ? AND user_id = ?", targetType, id, userID).Delete(&Review{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNoReview
		}
		return refresh(tx, targetType, id)
	})
}

// refresh recomputes the denormalised score on the target row.
func refresh(tx *gorm.DB, targetType string, id uint) error {
	table, ok := targetTable(targetType)
	if !ok {
		return ErrNotFound
	}
	var agg struct {
		Avg   float64
		Count int
	}
	if err := tx.Model(&Review{}).
		Select("COALESCE(AVG(stars), 0) AS avg, COUNT(*) AS count").
		Where("target_type = ? AND target_id = ?", targetType, id).
		Scan(&agg).Error; err != nil {
		return err
	}
	avg := float64(int(agg.Avg*10+0.5)) / 10
	return tx.Table(table).Where("id = ?", id).
		UpdateColumns(map[string]interface{}{"rating_avg": avg, "rating_count": agg.Count}).Error
}

// Summarize aggregates one item's reviews.
func (r *Repository) Summarize(targetType string, id uint) (Summary, error) {
	var rows []struct {
		Stars int
		N     int
	}
	if err := r.db.Model(&Review{}).Select("stars, COUNT(*) AS n").
		Where("target_type = ? AND target_id = ?", targetType, id).
		Group("stars").Scan(&rows).Error; err != nil {
		return Summary{}, err
	}
	var s Summary
	sum := 0
	for _, row := range rows {
		if row.Stars < 1 || row.Stars > 5 {
			continue
		}
		s.Distribution[5-row.Stars] = row.N
		s.Count += row.N
		sum += row.Stars * row.N
	}
	if s.Count > 0 {
		s.Average = float64(int(float64(sum)/float64(s.Count)*10+0.5)) / 10
	}
	return s, nil
}

// SortKey orders the list.
func order(sortName string) string {
	switch sortName {
	case "highest":
		return "item_reviews.stars DESC, item_reviews.created_at DESC, item_reviews.id DESC"
	case "lowest":
		return "item_reviews.stars ASC, item_reviews.created_at DESC, item_reviews.id DESC"
	default:
		return "item_reviews.created_at DESC, item_reviews.id DESC"
	}
}

// List returns a page of reviews. viewerID marks the viewer's own entry.
func (r *Repository) List(targetType string, id, viewerID uint, sortName string, page, limit int) ([]Entry, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	var rows []struct {
		Review
		FirstName string
		LastName  string
	}
	err := r.db.Table("item_reviews").
		Select("item_reviews.*, users.first_name, users.last_name").
		Joins("LEFT JOIN users ON users.id = item_reviews.user_id").
		Where("item_reviews.target_type = ? AND item_reviews.target_id = ?", targetType, id).
		Order(order(sortName)).
		Offset((page - 1) * limit).Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, entryOf(row.Review, row.FirstName, row.LastName, viewerID))
	}
	return out, nil
}

// Mine returns the viewer's own review, or nil.
func (r *Repository) Mine(targetType string, id, userID uint) (*Entry, error) {
	var review Review
	err := r.db.Where("target_type = ? AND target_id = ? AND user_id = ?", targetType, id, userID).Take(&review).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	e := entryOf(review, "", "", userID)
	return &e, nil
}

func entryOf(review Review, first, last string, viewerID uint) Entry {
	tags := []string{}
	_ = json.Unmarshal([]byte(review.Tags), &tags)
	return Entry{
		ID: review.ID, Stars: review.Stars, Tags: tags, Body: review.Body,
		Author: DisplayName(first, last), UserID: review.UserID, CreatedAt: review.CreatedAt,
		Mine: viewerID != 0 && review.UserID == viewerID,
	}
}

// DisplayName is "First L." — enough to read as a person, not enough to
// identify one in a public list.
func DisplayName(first, last string) string {
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)
	if first == "" {
		return "Student"
	}
	if last == "" {
		return first
	}
	r, _ := utf8.DecodeRuneInString(last)
	return first + " " + strings.ToUpper(string(r)) + "."
}
