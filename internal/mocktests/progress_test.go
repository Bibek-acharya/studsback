package mocktests

import (
	"testing"
	"time"
)

func TestProgressForUserSummarisesOnlyThatStudent(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepository(db)

	test := MockTest{Title: "Physics Unit 1", IsPublished: true}
	if err := db.Create(&test).Error; err != nil {
		t.Fatal(err)
	}
	for _, a := range []MockAttempt{
		{MockTestID: test.ID, UserID: 7, Score: 8, TotalQuestions: 10},
		{MockTestID: test.ID, UserID: 7, Score: 5, TotalQuestions: 10},
		{MockTestID: test.ID, UserID: 9, Score: 1, TotalQuestions: 10},
	} {
		a := a
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
	}

	got, err := repo.ProgressForUser(7)
	if err != nil {
		t.Fatal(err)
	}
	if got.Taken != 2 {
		t.Fatalf("taken = %d, want 2", got.Taken)
	}
	// (80 + 50) / 2 = 65: another student's attempt must not leak in.
	if got.AveragePercent != 65 {
		t.Fatalf("average = %d, want 65", got.AveragePercent)
	}
	if got.Last == nil || got.Last.Title != "Physics Unit 1" || got.Last.Percent != 50 {
		t.Fatalf("last = %+v, want the newest attempt (50%%)", got.Last)
	}

	empty, err := repo.ProgressForUser(404)
	if err != nil || empty.Taken != 0 || empty.Last != nil {
		t.Fatalf("empty = %+v, err %v", empty, err)
	}
}

func TestAttemptHistoryListsOnlyThatStudentNewestFirst(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepository(db)

	live := MockTest{Title: "Physics Unit 1", Subject: "Physics", Difficulty: "Hard", IsPublished: true}
	gone := MockTest{Title: "Removed test", IsPublished: true}
	db.Create(&live)
	db.Create(&gone)
	db.Create(&MockAttempt{MockTestID: live.ID, UserID: 7, Score: 8, TotalQuestions: 10})
	db.Create(&MockAttempt{MockTestID: gone.ID, UserID: 7, Score: 3, TotalQuestions: 10})
	db.Create(&MockAttempt{MockTestID: live.ID, UserID: 9, Score: 1, TotalQuestions: 10})
	db.Delete(&gone)

	got, err := repo.AttemptHistory(7, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("history = %d rows, want 2 (student 9's must not leak)", len(got))
	}
	if got[0].Title != "Mock test" || got[0].Percent != 30 {
		t.Fatalf("newest = %+v, want the deleted test as \"Mock test\" at 30%%", got[0])
	}
	if got[1].Title != "Physics Unit 1" || got[1].Subject != "Physics" || got[1].Difficulty != "Hard" || got[1].Percent != 80 {
		t.Fatalf("older = %+v", got[1])
	}

	limited, _ := repo.AttemptHistory(7, 1)
	if len(limited) != 1 {
		t.Fatalf("limit ignored: %d rows", len(limited))
	}
	none, err := repo.AttemptHistory(404, 200)
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("empty history = %v (nil=%v), err %v; want empty non-nil slice", none, none == nil, err)
	}
}

func TestProgressReportsTheBestScore(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepository(db)
	test := MockTest{Title: "Chem", IsPublished: true}
	db.Create(&test)
	db.Create(&MockAttempt{MockTestID: test.ID, UserID: 7, Score: 4, TotalQuestions: 10})
	db.Create(&MockAttempt{MockTestID: test.ID, UserID: 7, Score: 9, TotalQuestions: 10})
	got, err := repo.ProgressForUser(7)
	if err != nil {
		t.Fatal(err)
	}
	if got.BestPercent != 90 {
		t.Fatalf("best = %d, want 90", got.BestPercent)
	}
}

func TestSubmitRanksAgainstTodaysOtherStudents(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepository(db)
	svc := NewService(repo)
	test := createTest(t, svc, "Ranked")
	add := func(user uint, score int, at time.Time) {
		t.Helper()
		if err := db.Create(&MockAttempt{MockTestID: test.ID, UserID: user, Score: score, TotalQuestions: 4, CreatedAt: at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	add(8, 4, now) // ahead, twice, but one student
	add(8, 4, now)
	add(9, 0, now)                     // behind
	add(10, 4, now.Add(-48*time.Hour)) // ahead, but not today
	add(7, 4, now)                     // the student's own better run

	q := test.Questions[0]
	result, err := svc.SubmitTest(test.ID, 7, []AnswerInput{{QuestionID: q.ID, OptionID: q.CorrectOptionID}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Score != 1 || result.RankToday != 2 || result.RankedToday != 3 {
		t.Errorf("score %d, rank %d of %d; want 1, rank 2 of 3", result.Score, result.RankToday, result.RankedToday)
	}

	other := createTest(t, svc, "Averaged")
	if d, err := svc.GetPublicTest(other.ID); err != nil || d.AveragePercent != 0 || d.Attempts != 0 {
		t.Fatalf("untaken test = %+v, %v", d, err)
	}
	db.Create(&MockAttempt{MockTestID: other.ID, UserID: 1, Score: 1, TotalQuestions: 4})
	db.Create(&MockAttempt{MockTestID: other.ID, UserID: 2, Score: 4, TotalQuestions: 4})
	d, err := svc.GetPublicTest(other.ID)
	if err != nil || d.AveragePercent != 63 {
		t.Errorf("average = %+v, %v; want 63", d, err)
	}
}
