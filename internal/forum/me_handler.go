package forum

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
)

// requireStudentAccount keeps institution and provider tokens out: their ids
// come from other tables and can equal a student's id.
func requireStudentAccount(c *gin.Context) {
	uid, _ := c.Get("user_id")
	id, _ := uid.(uint)
	pid, _ := c.Get("provider_id")
	p, _ := pid.(uint)
	kind, _, ok := notification.ResolveAccount(strings.ToLower(strings.TrimSpace(c.GetString("user_role"))), id, p)
	if !ok || kind != "user" || id == 0 {
		response.Error(c, http.StatusForbidden, "My Posts is available to student accounts only")
		c.Abort()
		return
	}
	c.Next()
}

// isStudent is narrower than requireStudentAccount: admins share the user
// table but are not paid for posting.
func isStudent(c *gin.Context) bool {
	return strings.ToLower(strings.TrimSpace(c.GetString("user_role"))) == "student"
}

func meError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errDraftNotFound), errors.Is(err, errCommentNotFound), errors.Is(err, errNoCommunity):
		response.Error(c, http.StatusNotFound, err.Error())
	case errors.Is(err, errNotJoined):
		response.Error(c, http.StatusForbidden, err.Error())
	case errors.Is(err, errDraftLimit):
		response.Error(c, http.StatusConflict, err.Error())
	case errors.Is(err, errDraftTitle), errors.Is(err, errPublishTitle), errors.Is(err, errInvalidPostType), errors.Is(err, errTooManyTags), errors.Is(err, errTagTooLong), errors.Is(err, errPollOptions), errors.Is(err, errPollOptionLong):
		response.Error(c, http.StatusBadRequest, err.Error())
	default:
		log.Printf("forum: my posts request failed: %v", err)
		response.Error(c, http.StatusInternalServerError, "something went wrong, please try again")
	}
}

func pathID(c *gin.Context) (uint, bool) {
	id, err := ParseUint(c.Param("id"))
	if err != nil || id == 0 {
		response.Error(c, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return uint(id), true
}

func (h *Handler) MyPosts(c *gin.Context) {
	page := 1
	if p, err := ParseUint(c.DefaultQuery("page", "1")); err == nil && p > 0 && p < 1_000_000 {
		page = int(p)
	}
	posts, hasMore, totals, err := h.service.MyPosts(getUserID(c), c.Query("q"), c.Query("sort"), c.Query("community_id"), page)
	if err != nil {
		meError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Posts retrieved successfully", gin.H{"posts": posts, "has_more": hasMore, "totals": totals})
}

func (h *Handler) ListDrafts(c *gin.Context) {
	drafts, err := h.service.ListDrafts(getUserID(c))
	if err != nil {
		meError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Drafts retrieved successfully", gin.H{"drafts": drafts})
}

func (h *Handler) CreateDraft(c *gin.Context) {
	var req DraftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid request body")
		return
	}
	draft, err := h.service.CreateDraft(getUserID(c), req)
	if err != nil {
		meError(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Draft saved", draft)
}

func (h *Handler) UpdateDraft(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req DraftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid request body")
		return
	}
	draft, err := h.service.UpdateDraft(getUserID(c), id, req)
	if err != nil {
		meError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Draft saved", draft)
}

func (h *Handler) DeleteDraft(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.service.DeleteDraft(getUserID(c), id); err != nil {
		meError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Draft deleted", gin.H{})
}

func (h *Handler) PublishDraft(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	post, err := h.service.PublishDraft(getUserID(c), id)
	if err != nil {
		meError(c, err)
		return
	}
	if isStudent(c) {
		post.CoinsAwarded = h.service.awardPost(getUserID(c), post.ID)
	}
	response.Success(c, http.StatusCreated, "Post published", post)
}

func (h *Handler) DeleteOwnComment(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	deleted, err := h.service.DeleteOwnComment(getUserID(c), id)
	if err != nil {
		meError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Comment deleted", gin.H{"deleted_count": deleted})
}
