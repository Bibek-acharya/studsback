package invites

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

// optOutPerIPHourly is generous for people behind one campus NAT and still
// bounds what one client can make the unauthenticated endpoint do.
const optOutPerIPHourly = 30

const maxOptOutBytes = 4 << 10

type optOutRequest struct {
	Token string `json:"token"`
}

var errInvalidToken = &apiError{400, "invalid_token", "This unsubscribe link is invalid or has expired"}

// OptOut suppresses all invite mail to the mailbox the token was signed for.
// Repeating it is a no-op.
func (s *Service) OptOut(ctx context.Context, token string) error {
	now := s.deps.Now().UTC()
	hash, ok := s.deps.Tokens.Verify(token, now)
	if !ok {
		return errInvalidToken
	}
	// Detached: someone closing the page must still end up unsubscribed.
	err := s.db.WithContext(context.WithoutCancel(ctx)).
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "email_hash"}}, DoNothing: true}).
		Create(&Suppression{EmailHash: hash, CreatedAt: now}).Error
	if err != nil {
		logFailure("opt-out", 0, err)
	}
	return err
}

// OptOut is public: the signed token is the only credential. POST only, so a
// mail scanner following the link in the email unsubscribes nobody.
func (h *Handler) OptOut(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxOptOutBytes)
	var req optOutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, errInvalidToken)
		return
	}
	if err := h.svc.OptOut(c.Request.Context(), req.Token); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "unsubscribed"})
}
