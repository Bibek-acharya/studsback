package ratings

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"studsphere/backend/internal/shared/httpx"
	"studsphere/backend/internal/shared/response"
)

// Handler serves the review routes for both targets.
type Handler struct{ repo *Repository }

func NewHandler(repo *Repository) *Handler { return &Handler{repo: repo} }

type submitRequest struct {
	Stars int      `json:"stars"`
	Tags  []string `json:"tags"`
	Body  string   `json:"body"`
}

func (h *Handler) id(c *gin.Context) (uint, bool) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || n == 0 {
		response.Error(c, http.StatusBadRequest, "Invalid id")
		return 0, false
	}
	return uint(n), true
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNoReview):
		response.Error(c, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrOwnItem):
		response.Error(c, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrInvalidStars), errors.Is(err, ErrInvalidTag), errors.Is(err, ErrBodyTooLong):
		response.Error(c, http.StatusBadRequest, err.Error())
	default:
		response.Error(c, http.StatusInternalServerError, "Could not complete the request")
	}
}

// List handles GET .../:id/reviews. Public: the aggregate and the entries carry a
// display name only. `mine` is filled when a session cookie/header is valid; see
// routes.go for the optional-auth wiring.
func (h *Handler) List(target string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		if err := h.repo.Eligible(target, id, 0); err != nil {
			fail(c, err)
			return
		}
		viewer, _ := httpx.CurrentUserID(c)
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
		summary, err := h.repo.Summarize(target, id)
		if err != nil {
			fail(c, err)
			return
		}
		entries, err := h.repo.List(target, id, viewer, c.Query("sort"), page, limit)
		if err != nil {
			fail(c, err)
			return
		}
		var mine *Entry
		if viewer != 0 {
			if mine, err = h.repo.Mine(target, id, viewer); err != nil {
				fail(c, err)
				return
			}
		}
		response.Success(c, http.StatusOK, "Reviews fetched successfully", gin.H{
			"summary": summary, "reviews": entries, "mine": mine,
			"tags": gin.H{"positive": PositiveTags, "negative": NegativeTags},
		})
	}
}

// Submit handles PUT .../:id/reviews: create or edit the caller's review.
func (h *Handler) Submit(target string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		userID, ok := httpx.CurrentUserID(c)
		if !ok {
			response.Error(c, http.StatusUnauthorized, "Authentication required")
			return
		}
		var req submitRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "Invalid request body")
			return
		}
		in, err := Clean(req.Stars, req.Tags, req.Body)
		if err != nil {
			fail(c, err)
			return
		}
		if err := h.repo.Eligible(target, id, userID); err != nil {
			fail(c, err)
			return
		}
		if _, err := h.repo.Upsert(target, id, userID, in); err != nil {
			fail(c, err)
			return
		}
		summary, _ := h.repo.Summarize(target, id)
		mine, _ := h.repo.Mine(target, id, userID)
		response.Success(c, http.StatusOK, "Review saved", gin.H{"summary": summary, "mine": mine})
	}
}

// Delete handles DELETE .../:id/reviews: remove the caller's review.
func (h *Handler) Delete(target string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		userID, ok := httpx.CurrentUserID(c)
		if !ok {
			response.Error(c, http.StatusUnauthorized, "Authentication required")
			return
		}
		if err := h.repo.Delete(target, id, userID); err != nil {
			fail(c, err)
			return
		}
		summary, _ := h.repo.Summarize(target, id)
		response.Success(c, http.StatusOK, "Review removed", gin.H{"summary": summary})
	}
}
