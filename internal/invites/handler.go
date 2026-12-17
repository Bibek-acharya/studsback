package invites

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"studsphere/backend/internal/shared/httpx"
)

const maxRequestBytes = 64 << 10

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func refuse(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": message, "code": code})
}

func fail(c *gin.Context, err error) {
	var ae *apiError
	var le *limitError
	switch {
	case errors.As(err, &ae):
		refuse(c, ae.status, ae.code, ae.message)
	case errors.As(err, &le):
		seconds := int(math.Ceil(le.retryAfter.Seconds()))
		message := "You have reached today's invite limit"
		if le.code == "monthly_limit" {
			message = "You have reached the invite limit for the last 30 days"
		}
		c.Header("Retry-After", strconv.Itoa(seconds))
		c.JSON(http.StatusTooManyRequests, gin.H{"error": message, "code": le.code, "retry_after": seconds})
	default:
		refuse(c, http.StatusInternalServerError, "internal", "Something went wrong, please try again")
	}
}

func userID(c *gin.Context) uint {
	id, _ := httpx.CurrentUserID(c)
	return id
}

func inviteID(c *gin.Context) (uint, bool) {
	// 63 bits: the column is a bigint.
	id, err := strconv.ParseUint(c.Param("id"), 10, 63)
	if err != nil || id == 0 {
		fail(c, errNotFound)
		return 0, false
	}
	return uint(id), true
}

func (h *Handler) Send(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBytes)
	var req sendRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		refuse(c, http.StatusBadRequest, "invalid_request", "Invalid request body")
		return
	}
	res, err := h.svc.Send(c.Request.Context(), userID(c), req.Emails, req.Note)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *Handler) List(c *gin.Context) {
	out, err := h.svc.List(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func (h *Handler) Resend(c *gin.Context) {
	id, ok := inviteID(c)
	if !ok {
		return
	}
	view, err := h.svc.Resend(c.Request.Context(), userID(c), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": view})
}

func (h *Handler) Cancel(c *gin.Context) {
	id, ok := inviteID(c)
	if !ok {
		return
	}
	if err := h.svc.Cancel(c.Request.Context(), userID(c), id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "cancelled"})
}
