package mocktests

import "testing"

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
