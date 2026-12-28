package mocktests

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"studsphere/backend/internal/shared/sanitize"
)

// Domain errors surfaced to the handler as 400/404 responses.
var (
	ErrTestNotFound       = errors.New("mock test not found")
	ErrNoQuestions        = errors.New("a mock test needs at least one question")
	ErrNoCorrectOption    = errors.New("each question needs exactly one correct option")
	ErrTooFewOptions      = errors.New("each question needs at least two options")
	ErrEmptyQuestion      = errors.New("question text is required")
	ErrEmptyOption        = errors.New("option text is required")
	ErrDurationOutOfRange = errors.New("duration_minutes cannot be negative")
	ErrAttemptNotFound    = errors.New("attempt not found")
	ErrAttemptForbidden   = errors.New("attempt does not belong to you")
)

const (
	maxTitleLength        = 255
	maxQuestionTextLen    = 5000
	maxOptionTextLen      = 2000
	maxCourseYearLength   = 100
	maxQuestionsPerTest   = 500
	maxOptionsPerQuestion = 20
)

type Service struct {
	repo *Repository
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func normalizePageLimit(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	return page, limit
}

// ---------------------------------------------------------------- read paths

// GetTests returns the public (published-only) list projection.
func (s *Service) GetTests(filters TestFilters, page, limit int) ([]PublicMockTestSummaryDTO, int64, error) {
	page, limit = normalizePageLimit(page, limit)
	tests, total, err := s.repo.FindAll(filters, page, limit)
	if err != nil {
		return nil, 0, err
	}

	ids := make([]uint, 0, len(tests))
	for i := range tests {
		ids = append(ids, tests[i].ID)
	}
	counts, err := s.repo.QuestionCountsByTest(ids)
	if err != nil {
		// A missing count must not break the list; report zero instead.
		counts = map[uint]int{}
	}

	out := make([]PublicMockTestSummaryDTO, 0, len(tests))
	for i := range tests {
		out = append(out, toPublicSummary(&tests[i], counts[tests[i].ID]))
	}
	return out, total, nil
}

// FacetOptions returns the filter-panel vocabulary with counts.
func (s *Service) FacetOptions(levels, faculties []string) (map[string][]FacetOption, error) {
	return s.repo.FacetOptions(levels, faculties)
}

// GetAdminTests returns the admin list projection, including drafts.
func (s *Service) GetAdminTests(filters TestFilters, page, limit int) ([]AdminMockTestSummaryDTO, int64, error) {
	page, limit = normalizePageLimit(page, limit)
	tests, total, err := s.repo.FindAll(filters, page, limit)
	if err != nil {
		return nil, 0, err
	}

	ids := make([]uint, 0, len(tests))
	for i := range tests {
		ids = append(ids, tests[i].ID)
	}
	counts, err := s.repo.QuestionCountsByTest(ids)
	if err != nil {
		counts = map[uint]int{}
	}

	out := make([]AdminMockTestSummaryDTO, 0, len(tests))
	for i := range tests {
		out = append(out, AdminMockTestSummaryDTO{
			PublicMockTestSummaryDTO: toPublicSummary(&tests[i], counts[tests[i].ID]),
			IsPublished:              tests[i].IsPublished,
			CreatedBy:                tests[i].CreatedBy,
			Attempts:                 tests[i].Attempts,
		})
	}
	return out, total, nil
}

// GetPublishedTest returns the row a PUBLIC reader is allowed to see, and counts
// nothing.
//
// It exists separately from GetPublicTest because the two callers want different
// things from the same read. The handler needs the row BEFORE it knows whether the
// student is entitled to it — the paper is not served until the coin gate has
// answered — and a view counted for a read the student was refused is engagement
// reported for a paper they never saw. The gate's own ResourceLookup adapter also
// needs it, for the 404 and for the title a receipt should name, and a lookup that
// counted a view would inflate the counter once per gate call.
//
// It is the module's own definition of "a row the public may see" and it reuses
// FindTestByID's published-only scoping rather than restating is_published, so
// there is one answer to that question in this file.
func (s *Service) GetPublishedTest(id uint) (*MockTest, error) {
	test, err := s.repo.FindTestByID(id, true)
	if err != nil {
		return nil, ErrTestNotFound
	}
	return test, nil
}

// ServePublicTest projects an already-resolved published test into the public DTO
// and counts the view.
//
// Split from the resolve so the coin gate has a place to sit: the handler resolves,
// gates, and only then serves. See GetPublishedTest for why the count is here and
// not there.
func (s *Service) ServePublicTest(test *MockTest) *PublicMockTestDetailDTO {
	detail := toPublicDetail(test)
	// Decoration on the start page: without it the client just leaves it out.
	if avg, err := s.repo.AveragePercent(test.ID); err == nil {
		detail.AveragePercent = avg
	}
	// View counting is best-effort analytics.
	_ = s.repo.IncrementViews(test.ID)
	return &detail
}

// GetPublicTest returns the public detail projection without the answer key.
//
// It is the resolve-then-serve composition, kept as one call for the callers that
// have no gate to run between the two.
func (s *Service) GetPublicTest(id uint) (*PublicMockTestDetailDTO, error) {
	test, err := s.GetPublishedTest(id)
	if err != nil {
		return nil, err
	}
	return s.ServePublicTest(test), nil
}

// GetAdminTest returns the full graph including the answer key.
func (s *Service) GetAdminTest(id uint) (*MockTestDTO, error) {
	test, err := s.repo.FindTestByID(id, false)
	if err != nil {
		return nil, ErrTestNotFound
	}
	return toAdminDTO(test), nil
}

// --------------------------------------------------------------- write paths

func (s *Service) CreateTest(req CreateMockTestRequest, createdBy uint) (*MockTestDTO, error) {
	seeds, err := validateGraph(req.Questions)
	if err != nil {
		return nil, err
	}
	title := sanitize.TruncatePlainText(req.Title, maxTitleLength)
	if title == "" {
		return nil, errors.New("title is required")
	}

	test := &MockTest{
		Title:           title,
		Description:     sanitize.RichText(req.Description),
		Course:          sanitize.TruncatePlainText(req.Course, maxCourseYearLength),
		Year:            sanitize.TruncatePlainText(req.Year, maxCourseYearLength),
		DurationMinutes: durationOrZero(req.DurationMinutes),
		IsPublished:     req.IsPublished == nil || *req.IsPublished,
		CreatedBy:       createdBy,
	}
	if err := applyFacets(test, req.TestFacets); err != nil {
		return nil, err
	}
	if err := s.repo.CreateTestWithGraph(test, seeds); err != nil {
		return nil, err
	}
	return s.GetAdminTest(test.ID)
}

// UpdateTest replaces the graph atomically. When req.Questions is present it
// becomes the new complete set; otherwise only the scalars are updated.
func (s *Service) UpdateTest(id uint, req UpdateMockTestRequest) (*MockTestDTO, error) {
	test, err := s.repo.FindTestByIDWithoutGraph(id)
	if err != nil {
		return nil, ErrTestNotFound
	}

	if req.Title != nil {
		title := sanitize.TruncatePlainText(*req.Title, maxTitleLength)
		if title == "" {
			return nil, errors.New("title is required")
		}
		test.Title = title
	}
	if req.Description != nil {
		test.Description = sanitize.RichText(*req.Description)
	}
	if req.Course != nil {
		test.Course = sanitize.TruncatePlainText(*req.Course, maxCourseYearLength)
	}
	if req.Year != nil {
		test.Year = sanitize.TruncatePlainText(*req.Year, maxCourseYearLength)
	}
	if req.DurationMinutes != nil {
		duration, err := validateDuration(*req.DurationMinutes)
		if err != nil {
			return nil, err
		}
		test.DurationMinutes = duration
	}
	if err := patchFacets(test, req.TestFacetsPatch); err != nil {
		return nil, err
	}
	if req.IsPublished != nil {
		test.IsPublished = *req.IsPublished
	}

	if req.Questions == nil {
		if err := s.repo.UpdateTestScalars(test); err != nil {
			return nil, err
		}
		return s.GetAdminTest(id)
	}

	seeds, err := validateGraph(req.Questions)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceTestGraph(test, seeds); err != nil {
		return nil, err
	}
	return s.GetAdminTest(id)
}

func (s *Service) DeleteTest(id uint) error {
	if _, err := s.repo.FindTestByIDWithoutGraph(id); err != nil {
		return ErrTestNotFound
	}
	return s.repo.DeleteTest(id)
}

// nepalTime is Asia/Kathmandu as a fixed offset (no DST).
var nepalTime = time.FixedZone("Asia/Kathmandu", 5*3600+45*60)

// ------------------------------------------------------------------ grading

// SubmitTest grades an attempt server-side. Client-supplied scores, correctness
// flags or option text are ignored: the request only carries question_id and
// option_id pairs, and every pair is validated against this test's own graph.
//
// ── THIS IS NOT WHERE THE COIN GATE GOES, and the reason is the product ──────
//
// 02-architecture.md §10 names this function as the integration point for the coin
// check, and it is the obvious place: it is authenticated, it is where a student
// gets value from a paper, and it already has a user id. It is still the wrong
// place, and the reason is what has already happened by the time it runs.
//
// To reach SubmitTest a student has been through GetPublicTest, which returns
// PublicMockTestDetailDTO: every question text and every option text, for the
// whole paper. So a gate HERE would be a gate on the SCORE, after the content is
// already in the student's hands. Refusing it means:
//
//   - the student has consumed the resource and is told they get nothing for it,
//     which is strictly worse than the ungated product rather than a different
//     product;
//   - nothing is charged either, so the refusal is not even revenue — it is a
//     support ticket about a mark that will not appear;
//   - and it teaches the wrong model, because a student who opens twelve tabs
//     learns that the paper was free and the score was the toll.
//
// The gate belongs where the paper is RELEASED — handler.go GetTest, the only
// route in this module that returns a question or an option — and it is there.
//
// What this function DOES have to do, and does in the handler, is refuse a
// submission from a student who was never served the paper. The questions and
// option ids a submission needs are only obtainable from the paper, but they are
// small sequential integers, so without a check a student who was refused the
// content can enumerate them and read the ANSWER KEY off is_correct one bit at a
// time. That is a bypass of the gate rather than a use of it, so the handler
// asks the gate whether the student already holds the paper — a question that
// never spends, because the money moved at the serve and must not move twice.
//
// The DTO invariant below is untouched and is the reason the gate cannot be
// careless: is_correct and the explanations are the whole of what is at stake, and
// a gate that leaked the key would be worse than no gate.
func (s *Service) SubmitTest(id, userID uint, answers []AnswerInput) (*SubmitResultDTO, error) {
	test, err := s.repo.FindTestByID(id, true)
	if err != nil {
		return nil, ErrTestNotFound
	}
	if len(answers) == 0 {
		return nil, errors.New("at least one answer is required")
	}
	if len(answers) > len(test.Questions) {
		return nil, errors.New("too many answers for this mock test")
	}

	questionByID := make(map[uint]*MockQuestion, len(test.Questions))
	ownerByOptionID := make(map[uint]uint, len(test.Questions)*4)
	for i := range test.Questions {
		question := &test.Questions[i]
		questionByID[question.ID] = question
		for j := range question.Options {
			ownerByOptionID[question.Options[j].ID] = question.ID
		}
	}

	results := make([]QuestionResultDTO, 0, len(answers))
	answered := make(map[uint]bool, len(answers))
	correct := 0
	for _, answer := range answers {
		question, ok := questionByID[answer.QuestionID]
		if !ok {
			return nil, fmt.Errorf("question %d does not belong to this mock test", answer.QuestionID)
		}
		if answered[answer.QuestionID] {
			return nil, fmt.Errorf("duplicate answer for question %d", answer.QuestionID)
		}
		answered[answer.QuestionID] = true

		owner, ok := ownerByOptionID[answer.OptionID]
		if !ok {
			return nil, fmt.Errorf("option %d does not belong to this mock test", answer.OptionID)
		}
		if owner != answer.QuestionID {
			return nil, fmt.Errorf("option %d does not belong to question %d", answer.OptionID, answer.QuestionID)
		}

		isCorrect := question.CorrectOptionID != 0 && question.CorrectOptionID == answer.OptionID
		if isCorrect {
			correct++
		}
		results = append(results, QuestionResultDTO{
			QuestionID:       question.ID,
			SelectedOptionID: answer.OptionID,
			CorrectOptionID:  question.CorrectOptionID,
			IsCorrect:        isCorrect,
			Explanation:      question.Explanation,
		})
	}

	result := SubmitResultDTO{
		MockTestID:        test.ID,
		Score:             correct,
		TotalQuestions:    len(test.Questions),
		AnsweredQuestions: len(results),
		Results:           results,
	}
	result.ScorePercent = percentage(correct, len(test.Questions))

	payload, err := json.Marshal(results)
	if err != nil {
		return nil, err
	}
	attempt := &MockAttempt{
		MockTestID:        test.ID,
		UserID:            userID,
		Score:             result.Score,
		TotalQuestions:    result.TotalQuestions,
		AnsweredQuestions: result.AnsweredQuestions,
		ResultJSON:        string(payload),
	}
	if err := s.repo.CreateAttempt(attempt); err != nil {
		return nil, err
	}
	result.AttemptID = attempt.ID
	// The attempt is saved and graded; a missing rank must not fail it.
	now := time.Now().In(nepalTime)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, nepalTime)
	if rank, students, err := s.repo.RankSince(attempt, midnight); err != nil {
		log.Printf("mocktests: could not rank attempt %d: %v", attempt.ID, err)
	} else {
		result.RankToday, result.RankedToday = rank, students
	}
	return &result, nil
}

// GetAttempt returns a stored graded result, scoped to its owner.
func (s *Service) GetAttempt(attemptID, userID uint) (*SubmitResultDTO, error) {
	attempt, err := s.repo.FindAttemptByID(attemptID)
	if err != nil {
		return nil, ErrAttemptNotFound
	}
	if attempt.UserID != userID {
		return nil, ErrAttemptForbidden
	}

	var results []QuestionResultDTO
	if attempt.ResultJSON != "" {
		if err := json.Unmarshal([]byte(attempt.ResultJSON), &results); err != nil {
			results = nil
		}
	}
	result := SubmitResultDTO{
		AttemptID:         attempt.ID,
		MockTestID:        attempt.MockTestID,
		Score:             attempt.Score,
		TotalQuestions:    attempt.TotalQuestions,
		AnsweredQuestions: attempt.AnsweredQuestions,
		Results:           results,
	}
	result.ScorePercent = percentage(attempt.Score, attempt.TotalQuestions)
	return &result, nil
}

// --------------------------------------------------------------- validation

func validateDuration(minutes int) (int, error) {
	if minutes < 0 {
		return 0, ErrDurationOutOfRange
	}
	if minutes > 24*60 {
		return 0, errors.New("duration_minutes cannot exceed 1440")
	}
	return minutes, nil
}

func durationOrZero(minutes *int) int {
	if minutes == nil || *minutes < 0 {
		return 0
	}
	if *minutes > 24*60 {
		return 24 * 60
	}
	return *minutes
}

// validateGraph enforces: at least one question, at most a few hundred, every
// question needs at least two non-empty options, and exactly one option per
// question is flagged correct. It returns the sanitized seeds.
func validateGraph(questions []QuestionInput) ([]QuestionSeed, error) {
	if len(questions) == 0 {
		return nil, ErrNoQuestions
	}
	if len(questions) > maxQuestionsPerTest {
		return nil, fmt.Errorf("a mock test cannot have more than %d questions", maxQuestionsPerTest)
	}

	seeds := make([]QuestionSeed, 0, len(questions))
	for qi, question := range questions {
		// Question text is PLAIN text, not rich text: HTML-escaping it would
		// turn "2 < 3" into "2 &lt; 3" in storage and break the rendered
		// question. It is only trimmed and length-capped. Descriptions and
		// explanations stay rich-text sanitized.
		text := sanitize.TruncatePlainText(question.QuestionText, maxQuestionTextLen)
		if text == "" {
			return nil, fmt.Errorf("question %d: %w", qi+1, ErrEmptyQuestion)
		}
		if len(question.Options) < 2 {
			return nil, fmt.Errorf("question %d: %w", qi+1, ErrTooFewOptions)
		}
		if len(question.Options) > maxOptionsPerQuestion {
			return nil, fmt.Errorf("question %d: cannot have more than %d options", qi+1, maxOptionsPerQuestion)
		}

		correctCount := 0
		options := make([]OptionSeed, 0, len(question.Options))
		for oi, option := range question.Options {
			optionText := sanitize.TruncatePlainText(option.OptionText, maxOptionTextLen)
			if optionText == "" {
				return nil, fmt.Errorf("question %d option %d: %w", qi+1, oi+1, ErrEmptyOption)
			}
			if option.IsCorrect {
				correctCount++
			}
			options = append(options, OptionSeed{Text: optionText, IsCorrect: option.IsCorrect})
		}
		if correctCount != 1 {
			return nil, fmt.Errorf("question %d: %w", qi+1, ErrNoCorrectOption)
		}

		seeds = append(seeds, QuestionSeed{
			Text:        text,
			Explanation: sanitize.RichText(question.Explanation),
			Topic:       cleanTopic(question.Topic),
			Options:     options,
		})
	}
	return seeds, nil
}

func percentage(score, total int) float64 {
	if total <= 0 {
		return 0
	}
	value := float64(score) / float64(total) * 100
	return float64(int(value*100+0.5)) / 100
}

// ------------------------------------------------------------ DTO conversion

func toPublicSummary(test *MockTest, questionCount int) PublicMockTestSummaryDTO {
	return PublicMockTestSummaryDTO{
		ID:              test.ID,
		Title:           test.Title,
		Description:     test.Description,
		Course:          test.Course,
		Year:            test.Year,
		DurationMinutes: test.DurationMinutes,
		Level:           test.Level,
		Faculty:         test.Faculty,
		Subject:         test.Subject,
		Board:           test.Board,
		TestType:        test.TestType,
		Difficulty:      test.Difficulty,
		Views:           test.Views,
		Attempts:        test.Attempts,
		Rating:          test.RatingAvg,
		Reviews:         test.RatingCount,
		QuestionCount:   questionCount,
		TotalMarks:      questionCount,
		CreatedAt:       formatTime(test.CreatedAt),
		UpdatedAt:       formatTime(test.UpdatedAt),
	}
}

func toPublicDetail(test *MockTest) PublicMockTestDetailDTO {
	detail := PublicMockTestDetailDTO{
		ID:              test.ID,
		Title:           test.Title,
		Description:     test.Description,
		Course:          test.Course,
		Year:            test.Year,
		DurationMinutes: test.DurationMinutes,
		Level:           test.Level,
		Faculty:         test.Faculty,
		Subject:         test.Subject,
		Board:           test.Board,
		TestType:        test.TestType,
		Difficulty:      test.Difficulty,
		Views:           test.Views,
		QuestionCount:   len(test.Questions),
		TotalMarks:      len(test.Questions),
		Attempts:        test.Attempts,
		CreatedAt:       formatTime(test.CreatedAt),
		UpdatedAt:       formatTime(test.UpdatedAt),
		Questions:       make([]PublicMockQuestionDTO, 0, len(test.Questions)),
	}
	for i := range test.Questions {
		question := &test.Questions[i]
		publicQuestion := PublicMockQuestionDTO{
			ID:           question.ID,
			QuestionText: question.QuestionText,
			Topic:        question.Topic,
			Order:        question.Order,
			Options:      make([]PublicMockOptionDTO, 0, len(question.Options)),
		}
		for j := range question.Options {
			publicQuestion.Options = append(publicQuestion.Options, PublicMockOptionDTO{
				ID:         question.Options[j].ID,
				OptionText: question.Options[j].OptionText,
				Order:      question.Options[j].Order,
			})
		}
		detail.Questions = append(detail.Questions, publicQuestion)
	}
	return detail
}

func toAdminDTO(test *MockTest) *MockTestDTO {
	dto := &MockTestDTO{
		ID:              test.ID,
		Title:           test.Title,
		Description:     test.Description,
		Course:          test.Course,
		Year:            test.Year,
		DurationMinutes: test.DurationMinutes,
		Level:           test.Level,
		Faculty:         test.Faculty,
		Subject:         test.Subject,
		Board:           test.Board,
		TestType:        test.TestType,
		Difficulty:      test.Difficulty,
		IsPublished:     test.IsPublished,
		Views:           test.Views,
		Attempts:        test.Attempts,
		QuestionCount:   len(test.Questions),
		CreatedBy:       test.CreatedBy,
		CreatedAt:       formatTime(test.CreatedAt),
		UpdatedAt:       formatTime(test.UpdatedAt),
		Questions:       make([]MockQuestionDTO, 0, len(test.Questions)),
	}
	for i := range test.Questions {
		question := &test.Questions[i]
		adminQuestion := MockQuestionDTO{
			ID:              question.ID,
			QuestionText:    question.QuestionText,
			Explanation:     question.Explanation,
			Topic:           question.Topic,
			Order:           question.Order,
			CorrectOptionID: question.CorrectOptionID,
			Options:         make([]MockOptionDTO, 0, len(question.Options)),
		}
		for j := range question.Options {
			adminQuestion.Options = append(adminQuestion.Options, MockOptionDTO{
				ID:         question.Options[j].ID,
				OptionText: question.Options[j].OptionText,
				Order:      question.Options[j].Order,
			})
		}
		dto.Questions = append(dto.Questions, adminQuestion)
	}
	return dto
}

// maxTopicBytes keeps a topic inside the varchar(80) column (80 bytes is never
// more than 80 characters).
const maxTopicBytes = 80

// cleanTopic trims a topic label and caps it on a rune boundary. A topic is a
// plain label rendered as text, never as HTML.
func cleanTopic(raw string) string {
	return sanitize.TruncatePlainText(raw, maxTopicBytes)
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// ProgressDTO is the student's own mock-test record for the dashboard.
type ProgressDTO struct {
	Taken          int                 `json:"taken"`
	AveragePercent int                 `json:"average_percent"`
	BestPercent    int                 `json:"best_percent"`
	Last           *ProgressAttemptDTO `json:"last"`
}

// ProgressAttemptDTO is the most recent graded run.
type ProgressAttemptDTO struct {
	AttemptID uint      `json:"attempt_id"`
	TestID    uint      `json:"test_id"`
	Title     string    `json:"title"`
	Score     int       `json:"score"`
	Total     int       `json:"total_questions"`
	Percent   int       `json:"percent"`
	At        time.Time `json:"at"`
}

// GetProgress returns the signed-in student's attempt summary.
func (s *Service) GetProgress(userID uint) (*ProgressDTO, error) {
	summary, err := s.repo.ProgressForUser(userID)
	if err != nil {
		return nil, err
	}
	out := &ProgressDTO{Taken: summary.Taken, AveragePercent: summary.AveragePercent, BestPercent: summary.BestPercent}
	if summary.Last != nil {
		l := summary.Last
		out.Last = &ProgressAttemptDTO{
			AttemptID: l.AttemptID, TestID: l.TestID, Title: l.Title,
			Score: l.Score, Total: l.Total, Percent: l.Percent, At: l.At,
		}
	}
	return out, nil
}

// historyLimit caps the dashboard's history table.
const historyLimit = 200

// GetHistory returns the signed-in student's graded runs, newest first.
func (s *Service) GetHistory(userID uint) ([]HistoryAttempt, error) {
	return s.repo.AttemptHistory(userID, historyLimit)
}
