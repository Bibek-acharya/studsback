package mocktests

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// OptionSeed is one option as supplied by an admin. IDs are assigned by the
// database, so the answer key is resolved structurally after the insert.
type OptionSeed struct {
	Text      string
	IsCorrect bool
}

// QuestionSeed is one question with its ordered options.
type QuestionSeed struct {
	Text        string
	Explanation string
	Topic       string
	Options     []OptionSeed
}

type TestFilters struct {
	Search        string
	Course        string
	Year          string
	PublishedOnly bool
	Facets        FacetFilters
	// Sort is one of the Sort* constants; anything else keeps the default.
	Sort string
}

const (
	SortPopular  = "popular"
	SortNewest   = "newest"
	SortShortest = "shortest"
	SortRating   = "rating"
)

// orderClause maps the public sort names to a fixed ORDER BY. The value never
// comes from the client verbatim, so nothing is interpolated into the query.
// Newest is the default; every clause ends on id so pages never overlap.
func orderClause(sort string) string {
	switch sort {
	case SortPopular:
		return "attempts DESC, views DESC, created_at DESC, id DESC"
	case SortRating:
		return "rating_avg DESC, rating_count DESC, created_at DESC, id DESC"
	case SortShortest:
		// Unspecified durations (0) sort last, not first.
		return "CASE WHEN duration_minutes > 0 THEN 0 ELSE 1 END, duration_minutes ASC, created_at DESC, id DESC"
	default:
		return "created_at DESC, id DESC"
	}
}

func (r *Repository) buildQuery(filters TestFilters) *gorm.DB {
	q := r.db.Model(&MockTest{})
	if filters.PublishedOnly {
		q = q.Where("is_published = ?", true)
	}
	if search := strings.TrimSpace(filters.Search); search != "" {
		// The columns are compared through LOWER(), so the pattern must be
		// lowercased too — otherwise a mixed-case query never matches.
		like := "%" + strings.ToLower(search) + "%"
		q = q.Where("LOWER(title) LIKE ? OR LOWER(description) LIKE ? OR LOWER(course) LIKE ?", like, like, like)
	}
	if course := strings.TrimSpace(filters.Course); course != "" {
		q = q.Where("LOWER(course) LIKE ?", "%"+strings.ToLower(course)+"%")
	}
	if filters.Year != "" {
		q = q.Where("year = ?", filters.Year)
	}
	q = applyFacetFilters(q, filters.Facets)
	return q
}

func (r *Repository) FindAll(filters TestFilters, page, limit int) ([]MockTest, int64, error) {
	var total int64
	if err := r.buildQuery(filters).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var tests []MockTest
	err := r.buildQuery(filters).
		Order(orderClause(filters.Sort)).
		Offset((page - 1) * limit).
		Limit(limit).
		Find(&tests).Error
	if err != nil {
		return nil, 0, err
	}
	return tests, total, nil
}

// FindTestByID loads a test with its ordered questions and options. When
// publishedOnly is true an unpublished test is reported as not found.
func (r *Repository) FindTestByID(id uint, publishedOnly bool) (*MockTest, error) {
	var test MockTest
	q := r.db.
		Preload("Questions", func(db *gorm.DB) *gorm.DB {
			return db.Order("\"order\" ASC, id ASC")
		}).
		Preload("Questions.Options", func(db *gorm.DB) *gorm.DB {
			return db.Order("\"order\" ASC, id ASC")
		})
	if publishedOnly {
		q = q.Where("is_published = ?", true)
	}
	if err := q.First(&test, id).Error; err != nil {
		return nil, err
	}
	return &test, nil
}

// FindTestByIDWithoutGraph loads only the test scalars.
func (r *Repository) FindTestByIDWithoutGraph(id uint) (*MockTest, error) {
	var test MockTest
	if err := r.db.First(&test, id).Error; err != nil {
		return nil, err
	}
	return &test, nil
}

// QuestionCountsByTest returns the question count per test ID for the given
// page of tests.
func (r *Repository) QuestionCountsByTest(ids []uint) (map[uint]int, error) {
	counts := make(map[uint]int, len(ids))
	if len(ids) == 0 {
		return counts, nil
	}
	type row struct {
		MockTestID uint
		Total      int
	}
	var rows []row
	err := r.db.Model(&MockQuestion{}).
		Select("mock_test_id, COUNT(*) as total").
		Where("mock_test_id IN ?", ids).
		Group("mock_test_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, rw := range rows {
		counts[rw.MockTestID] = rw.Total
	}
	return counts, nil
}

// CreateTestWithGraph inserts the test and its full question/option graph in a
// single transaction. Option IDs are assigned by the database and the answer
// key is written as the concrete option ID of the is_correct option. Any
// failure rolls the whole graph back.
func (r *Repository) CreateTestWithGraph(test *MockTest, seeds []QuestionSeed) error {
	// IsPublished has a DEFAULT TRUE tag, and GORM both omits zero values with
	// a database default and reads that default back into the struct. The
	// requested value is therefore captured first and an explicit draft is
	// written inside the same transaction.
	requested := test.IsPublished
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Questions", "Questions.Options").Create(test).Error; err != nil {
			return err
		}
		if !requested {
			if err := tx.Model(&MockTest{}).
				Where("id = ?", test.ID).
				UpdateColumn("is_published", false).Error; err != nil {
				return err
			}
		}
		test.IsPublished = requested
		return insertGraph(tx, test.ID, seeds)
	})
}

// ReplaceTestGraph swaps the question/option graph of an existing test
// atomically: old options and questions are removed, the parent scalars are
// saved, and the new graph is inserted. A failure at any point leaves the
// previous graph untouched.
func (r *Repository) ReplaceTestGraph(test *MockTest, seeds []QuestionSeed) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var questionIDs []uint
		if err := tx.Model(&MockQuestion{}).Where("mock_test_id = ?", test.ID).Pluck("id", &questionIDs).Error; err != nil {
			return err
		}
		if len(questionIDs) > 0 {
			if err := tx.Where("mock_question_id IN ?", questionIDs).Delete(&MockOption{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("mock_test_id = ?", test.ID).Delete(&MockQuestion{}).Error; err != nil {
			return err
		}
		if err := tx.Omit("Questions", "Questions.Options").Save(test).Error; err != nil {
			return err
		}
		return insertGraph(tx, test.ID, seeds)
	})
}

// insertGraph creates the questions and options of one test and links the
// answer key. It must be called inside a transaction.
func insertGraph(tx *gorm.DB, testID uint, seeds []QuestionSeed) error {
	for qi, seed := range seeds {
		question := MockQuestion{
			MockTestID:   testID,
			QuestionText: seed.Text,
			Explanation:  seed.Explanation,
			Topic:        seed.Topic,
			Order:        qi + 1,
		}
		// Insert the question first so options can reference it.
		if err := tx.Omit("Options").Create(&question).Error; err != nil {
			return err
		}

		correctOptionID := uint(0)
		options := make([]MockOption, 0, len(seed.Options))
		for oi, optionSeed := range seed.Options {
			option := MockOption{
				MockQuestionID: question.ID,
				OptionText:     optionSeed.Text,
				Order:          oi + 1,
			}
			if err := tx.Create(&option).Error; err != nil {
				return err
			}
			if optionSeed.IsCorrect {
				correctOptionID = option.ID
			}
			options = append(options, option)
		}
		if correctOptionID == 0 {
			return ErrNoCorrectOption
		}

		if err := tx.Model(&MockQuestion{}).
			Where("id = ?", question.ID).
			UpdateColumn("correct_option_id", correctOptionID).Error; err != nil {
			return err
		}

		question.CorrectOptionID = correctOptionID
		question.Options = options
	}
	return nil
}

// UpdateTestScalars saves only the parent row, leaving the graph alone.
func (r *Repository) UpdateTestScalars(test *MockTest) error {
	return r.db.Omit("Questions", "Questions.Options").Save(test).Error
}

// DeleteTest soft-deletes the test and hard-deletes its graph so a soft-delete
// can never leave orphaned options behind.
func (r *Repository) DeleteTest(id uint) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var questionIDs []uint
		if err := tx.Model(&MockQuestion{}).Where("mock_test_id = ?", id).Pluck("id", &questionIDs).Error; err != nil {
			return err
		}
		if len(questionIDs) > 0 {
			if err := tx.Where("mock_question_id IN ?", questionIDs).Delete(&MockOption{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("mock_test_id = ?", id).Delete(&MockQuestion{}).Error; err != nil {
			return err
		}
		return tx.Delete(&MockTest{}, id).Error
	})
}

func (r *Repository) IncrementViews(id uint) error {
	return r.db.Model(&MockTest{}).
		Where("id = ?", id).
		UpdateColumn("views", gorm.Expr("views + 1")).Error
}

// CreateAttempt stores a graded attempt and bumps the test attempt counter in
// one transaction.
func (r *Repository) CreateAttempt(attempt *MockAttempt) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(attempt).Error; err != nil {
			return err
		}
		return tx.Model(&MockTest{}).
			Where("id = ?", attempt.MockTestID).
			UpdateColumn("attempts", gorm.Expr("attempts + 1")).Error
	})
}

// AveragePercent is the mean score of every attempt at a test, 0 with none.
func (r *Repository) AveragePercent(testID uint) (int, error) {
	var avg float64
	err := r.db.Model(&MockAttempt{}).
		Where("mock_test_id = ? AND total_questions > 0", testID).
		Select("COALESCE(AVG(score * 100.0 / total_questions), 0)").
		Scan(&avg).Error
	return int(avg + 0.5), err
}

// RankSince places an attempt among the students who took the same test since
// the given time. Students are counted once, and the attempt's owner is never
// ranked against their own other attempts.
func (r *Repository) RankSince(attempt *MockAttempt, since time.Time) (rank, students int, err error) {
	taken := func() *gorm.DB {
		return r.db.Model(&MockAttempt{}).Distinct("user_id").
			Where("mock_test_id = ? AND created_at >= ?", attempt.MockTestID, since)
	}
	var all, ahead int64
	if err := taken().Count(&all).Error; err != nil {
		return 0, 0, err
	}
	if err := taken().Where("user_id <> ? AND score > ?", attempt.UserID, attempt.Score).Count(&ahead).Error; err != nil {
		return 0, 0, err
	}
	return int(ahead) + 1, int(all), nil
}

func (r *Repository) FindAttemptByID(id uint) (*MockAttempt, error) {
	var attempt MockAttempt
	if err := r.db.First(&attempt, id).Error; err != nil {
		return nil, err
	}
	return &attempt, nil
}

// ProgressSummary is a student's mock-test record, reduced to what the
// dashboard shows.
type ProgressSummary struct {
	Taken          int
	AveragePercent int
	BestPercent    int
	Last           *ProgressAttempt
}

// ProgressAttempt is one graded run with its test's title.
type ProgressAttempt struct {
	AttemptID uint
	TestID    uint
	Title     string
	Score     int
	Total     int
	Percent   int
	At        time.Time
}

// HistoryAttempt is one graded run in the student's history.
type HistoryAttempt struct {
	AttemptID  uint      `json:"attempt_id"`
	TestID     uint      `json:"test_id"`
	Title      string    `json:"title"`
	Subject    string    `json:"subject"`
	Difficulty string    `json:"difficulty"`
	Score      int       `json:"score"`
	Total      int       `json:"total_questions"`
	Percent    int       `json:"percent"`
	At         time.Time `json:"at"`
}

// AttemptHistory lists the student's own graded runs, newest first, capped at
// limit. A run whose test was since deleted keeps its score under the title
// "Mock test". The result is never nil.
func (r *Repository) AttemptHistory(userID uint, limit int) ([]HistoryAttempt, error) {
	var rows []struct {
		ID         uint
		MockTestID uint
		Score      int
		Total      int
		CreatedAt  time.Time
		Title      string
		Subject    string
		Difficulty string
	}
	err := r.db.Table("mock_attempts AS a").
		Select("a.id, a.mock_test_id, a.score, a.total_questions AS total, a.created_at, COALESCE(t.title, '') AS title, COALESCE(t.subject, '') AS subject, COALESCE(t.difficulty, '') AS difficulty").
		Joins("LEFT JOIN mock_tests t ON t.id = a.mock_test_id AND t.deleted_at IS NULL").
		Where("a.user_id = ?", userID).
		Order("a.created_at DESC, a.id DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]HistoryAttempt, 0, len(rows))
	for _, row := range rows {
		title := row.Title
		if title == "" {
			title = "Mock test"
		}
		out = append(out, HistoryAttempt{
			AttemptID: row.ID, TestID: row.MockTestID, Title: title,
			Subject: row.Subject, Difficulty: row.Difficulty,
			Score: row.Score, Total: row.Total,
			Percent: percentOf(row.Score, row.Total), At: row.CreatedAt,
		})
	}
	return out, nil
}

func percentOf(score, total int) int {
	if total <= 0 {
		return 0
	}
	return int(float64(score)*100/float64(total) + 0.5)
}

// ProgressForUser summarises every attempt the student has made. The average is
// the mean of per-attempt percentages, so a long paper does not outweigh a
// short one. Attempts whose test was deleted still count; the title falls back
// to a generic label.
func (r *Repository) ProgressForUser(userID uint) (*ProgressSummary, error) {
	var rows []struct {
		ID         uint
		MockTestID uint
		Score      int
		Total      int
		CreatedAt  time.Time
		Title      string
	}
	err := r.db.Table("mock_attempts AS a").
		Select("a.id, a.mock_test_id, a.score, a.total_questions AS total, a.created_at, COALESCE(t.title, '') AS title").
		Joins("LEFT JOIN mock_tests t ON t.id = a.mock_test_id AND t.deleted_at IS NULL").
		Where("a.user_id = ?", userID).
		Order("a.created_at DESC, a.id DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := &ProgressSummary{Taken: len(rows)}
	if len(rows) == 0 {
		return out, nil
	}
	sum := 0
	for _, row := range rows {
		pct := percentOf(row.Score, row.Total)
		sum += pct
		if pct > out.BestPercent {
			out.BestPercent = pct
		}
	}
	out.AveragePercent = (sum + len(rows)/2) / len(rows)
	first := rows[0]
	title := first.Title
	if title == "" {
		title = "Mock test"
	}
	out.Last = &ProgressAttempt{
		AttemptID: first.ID, TestID: first.MockTestID, Title: title,
		Score: first.Score, Total: first.Total,
		Percent: percentOf(first.Score, first.Total), At: first.CreatedAt,
	}
	return out, nil
}
