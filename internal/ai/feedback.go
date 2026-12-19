// internal/ai/feedback.go
//
// Thumbs feedback on AI answers.
//
// Every fallback answer is already logged server-side by the `ai:` log lines in
// service.go; this file adds the other half of the miss record, the rating a
// student gives an answer, so a bad answer can be found again from its rows
// instead of from a log line alone.

package ai

import (
	"errors"
	"log"
	"net/http"
	"time"

	"studsphere/backend/internal/shared/response"

	"github.com/gin-gonic/gin"
)

// Feedback is one thumbs rating on an answer, stored in ai_feedback.
type Feedback struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Message   string    `gorm:"type:text" json:"message"`
	Answer    string    `gorm:"type:text" json:"answer"`
	Rating    string    `gorm:"size:8;not null" json:"rating"`
	SessionID string    `gorm:"size:64" json:"session_id"`
	CreatedAt time.Time `json:"created_at"`
}

func (Feedback) TableName() string { return "ai_feedback" }

// FeedbackRequest is the body of POST /api/v1/ai/feedback.
type FeedbackRequest struct {
	Message   string `json:"message"`
	Answer    string `json:"answer"`
	Rating    string `json:"rating"`
	SessionID string `json:"session_id"`
}

// RecordFeedback stores one rating. The row is the whole record.
func (s *Service) RecordFeedback(f *Feedback) error {
	if s.db == nil {
		return errors.New("no database configured")
	}
	return s.db.Create(f).Error
}

// Feedback handles POST /api/v1/ai/feedback with a JSON body of
// { message, answer, rating, session_id }. rating is "up" or "down"; a stored
// rating answers 201 with the row's id.
//
// It does not require the LLM to be configured: the answer being rated was
// already produced, and losing its rating because the model is disabled would
// throw away the only record of it.
func (h *Handler) Feedback(c *gin.Context) {
	var req FeedbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.Rating != "up" && req.Rating != "down" {
		response.Error(c, http.StatusBadRequest, `rating must be "up" or "down"`)
		return
	}

	row := Feedback{
		Message:   req.Message,
		Answer:    req.Answer,
		Rating:    req.Rating,
		SessionID: req.SessionID,
	}
	if err := h.service.RecordFeedback(&row); err != nil {
		log.Printf("ai: saving feedback failed: %v", err)
		response.Error(c, http.StatusInternalServerError, "Could not save feedback")
		return
	}
	response.Success(c, http.StatusCreated, "Feedback recorded", gin.H{"id": row.ID})
}
