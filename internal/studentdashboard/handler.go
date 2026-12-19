package studentdashboard

import (
	"net/http"
	"strconv"

	"studsphere/backend/internal/shared/response"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) GetService() *Service {
	return h.service
}

func (h *Handler) GetInvites(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))

	invites, total, err := h.service.GetInvites(id, page, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to retrieve invites")
		return
	}

	response.Success(c, http.StatusOK, "Invites retrieved successfully", gin.H{
		"invites": invites,
		"meta": gin.H{
			"total": total,
			"page":  page,
			"limit": limit,
		},
	})
}

func (h *Handler) GetInviteByID(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)
	inviteID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid invite ID")
		return
	}

	invite, err := h.service.GetInviteByID(uint(inviteID), id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Invite not found")
		return
	}

	response.Success(c, http.StatusOK, "Invite retrieved successfully", invite)
}

func (h *Handler) AcceptInvite(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)
	inviteID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid invite ID")
		return
	}

	invite, err := h.service.AcceptInvite(uint(inviteID), id)
	if err != nil {
		if err.Error() == "invite already processed" {
			response.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		response.Error(c, http.StatusNotFound, "Invite not found")
		return
	}

	response.Success(c, http.StatusOK, "Invite accepted successfully", invite)
}

func (h *Handler) DeclineInvite(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)
	inviteID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid invite ID")
		return
	}

	invite, err := h.service.DeclineInvite(uint(inviteID), id)
	if err != nil {
		if err.Error() == "invite already processed" {
			response.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		response.Error(c, http.StatusNotFound, "Invite not found")
		return
	}

	response.Success(c, http.StatusOK, "Invite declined successfully", invite)
}

func (h *Handler) SaveInvite(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)
	inviteID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid invite ID")
		return
	}

	invite, err := h.service.SaveInvite(uint(inviteID), id)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Invite not found")
		return
	}

	response.Success(c, http.StatusOK, "Invite saved successfully", invite)
}

func (h *Handler) GetBookmarks(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	bookmarks, total, err := h.service.GetBookmarks(id, page, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to retrieve bookmarks")
		return
	}

	response.Success(c, http.StatusOK, "Bookmarks retrieved successfully", gin.H{
		"bookmarks": toBookmarkResponses(bookmarks),
		"meta": gin.H{
			"total": total,
			"page":  page,
			"limit": limit,
		},
	})
}

func (h *Handler) CreateBookmark(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)

	var req BookmarkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	bookmark, err := h.service.CreateBookmark(id, req)
	if err != nil {
		if err.Error() == "already bookmarked" {
			response.Error(c, http.StatusConflict, err.Error())
			return
		}
		response.Error(c, http.StatusInternalServerError, "Failed to create bookmark")
		return
	}

	response.Success(c, http.StatusCreated, "Bookmark created successfully", toBookmarkResponse(bookmark))
}

func (h *Handler) DeleteBookmark(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)
	bookmarkID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid bookmark ID")
		return
	}

	if err := h.service.DeleteBookmark(uint(bookmarkID), id); err != nil {
		if err.Error() == "record not found" {
			response.Error(c, http.StatusNotFound, "Bookmark not found")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Failed to delete bookmark")
		return
	}

	response.Success(c, http.StatusOK, "Bookmark deleted successfully", nil)
}

func (h *Handler) GetBookmarksByType(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)
	itemType := c.Param("type")

	bookmarks, err := h.service.GetBookmarksByType(id, itemType)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to retrieve bookmarks")
		return
	}

	response.Success(c, http.StatusOK, "Bookmarks retrieved successfully", toBookmarkResponses(bookmarks))
}

func (h *Handler) GetDashboardStats(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)

	stats, err := h.service.GetDashboardStats(id)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to retrieve dashboard stats")
		return
	}

	response.Success(c, http.StatusOK, "Dashboard stats retrieved successfully", stats)
}

func (h *Handler) GetRecentApplications(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)

	apps, err := h.service.GetRecentApplications(id)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to retrieve recent applications")
		return
	}

	response.Success(c, http.StatusOK, "Recent applications retrieved successfully", gin.H{
		"applications": apps,
	})
}

func (h *Handler) GetMyApplications(c *gin.Context) {
	userID, _ := c.Get("user_id")
	id := userID.(uint)

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	apps, total, err := h.service.GetMyApplications(id, page, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to retrieve applications")
		return
	}

	response.Success(c, http.StatusOK, "Applications retrieved successfully", gin.H{
		"applications": apps,
		"meta": gin.H{
			"total": total,
			"page":  page,
			"limit": limit,
		},
	})
}

func toBookmarkResponse(b *Bookmark) BookmarkResponse {
	return BookmarkResponse{
		ID:        b.ID,
		CreatedAt: b.CreatedAt,
		UserID:    b.UserID,
		ItemID:    b.ItemID,
		ItemType:  b.ItemType,
	}
}

func toBookmarkResponses(bookmarks []Bookmark) []BookmarkResponse {
	responses := make([]BookmarkResponse, len(bookmarks))
	for i, b := range bookmarks {
		responses[i] = toBookmarkResponse(&b)
	}
	return responses
}

