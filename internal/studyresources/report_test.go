package studyresources

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func reportCall(userID any, body string) int {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/:id/report", func(c *gin.Context) {
		if userID != nil {
			c.Set("user_id", userID)
		}
	}, (&Handler{}).ReportResource)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/5/report", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w.Code
}

func TestReportResourceRejectsAnonymousAndBadReason(t *testing.T) {
	if got := reportCall(nil, `{"reason":"Something else"}`); got != http.StatusUnauthorized {
		t.Fatalf("anonymous: got %d", got)
	}
	if got := reportCall(uint(1), `{"reason":"because"}`); got != http.StatusBadRequest {
		t.Fatalf("bad reason: got %d", got)
	}
}
