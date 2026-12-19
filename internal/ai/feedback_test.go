package ai

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"studsphere/backend/internal/shared/config"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newFeedbackTestRouter builds the AI routes over an in-memory SQLite database
// holding ai_feedback, and returns the router with that database.
//
// SQLite rather than the Postgres _pg_test.go harness on purpose: the handler
// is plain GORM, so the row it writes can be checked on either dialect, and an
// in-memory database runs this test everywhere instead of skipping when
// TEST_DATABASE_DSN is unset.
func newFeedbackTestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	// NewService builds the LLM provider from AppConfig, which must not be nil.
	// Restored afterwards so this test leaves the package's globals as it found them.
	prevConfig := config.AppConfig
	if prevConfig == nil {
		config.AppConfig = &config.Config{}
	}
	t.Cleanup(func() { config.AppConfig = prevConfig })

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&Feedback{}); err != nil {
		t.Fatalf("migrate ai_feedback: %v", err)
	}

	router := gin.New()
	RegisterRoutes(router, NewHandler(NewService(db)))
	return router, db
}

func TestFeedbackHandler(t *testing.T) {
	router, db := newFeedbackTestRouter(t)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/feedback", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	w := post(`{"message":"Which colleges offer BSc CSIT?","answer":"KIST College offers BIT.","rating":"down","session_id":"sai_1"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", w.Code, w.Body.String())
	}

	var row Feedback
	if err := db.First(&row).Error; err != nil {
		t.Fatalf("no feedback row stored: %v", err)
	}
	if row.Message != "Which colleges offer BSc CSIT?" ||
		row.Answer != "KIST College offers BIT." ||
		row.Rating != "down" ||
		row.SessionID != "sai_1" {
		t.Fatalf("stored row = %+v", row)
	}
	if row.CreatedAt.IsZero() {
		t.Fatal("created_at was not set")
	}

	// An invalid rating is rejected and writes nothing.
	if w := post(`{"message":"m","answer":"a","rating":"sideways","session_id":"sai_1"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid rating status = %d, want 400; body: %s", w.Code, w.Body.String())
	}
	var count int64
	db.Model(&Feedback{}).Count(&count)
	if count != 1 {
		t.Fatalf("rows after invalid rating = %d, want 1", count)
	}
}
