package studyresources

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeViewGate struct{ allow bool }

func (g fakeViewGate) AuthorizeDownload(context.Context, uint, string, uint64, string) DownloadDecision {
	return DownloadDecision{Allowed: true}
}
func (g fakeViewGate) CanView(context.Context, uint, string, uint64) (bool, error) {
	return g.allow, nil
}

// plainGate has no CanView, so /view must fail closed.
type plainGate struct{}

func (plainGate) AuthorizeDownload(context.Context, uint, string, uint64, string) DownloadDecision {
	return DownloadDecision{Allowed: true}
}

func TestViewRouteRefusesAStudentWhoHasNotUnlocked(t *testing.T) {
	db := openTestDB(t)
	if err := db.AutoMigrate(&StudyResource{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	pdf := &StudyResource{
		Title: "Physics", ResourceType: TypePastQuestions, FileName: "p.pdf",
		FilePath: "study-resources/p.pdf", FileSize: 10, MimeType: "application/pdf", IsPublished: true,
	}
	repo := NewRepository(db)
	if err := repo.CreateResource(pdf); err != nil {
		t.Fatalf("seed: %v", err)
	}

	gin.SetMode(gin.TestMode)
	for name, tc := range map[string]struct {
		gate DownloadGate
		want int
	}{
		"locked":               {fakeViewGate{allow: false}, http.StatusForbidden},
		"gate without CanView": {plainGate{}, http.StatusForbidden},
		// Allowed gets past the gate and reaches storage, which has no object here.
		"unlocked": {fakeViewGate{allow: true}, http.StatusNotFound},
	} {
		r := gin.New()
		r.GET("/api/v1/study-resources/:id/view", NewHandler(NewService(repo)).WithDownloadGate(tc.gate).ViewResource)
		if rec := get(t, r, "/api/v1/study-resources/1/view"); rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d", name, rec.Code, tc.want)
		}
	}
}
