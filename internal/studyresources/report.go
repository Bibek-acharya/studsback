package studyresources

import (
	"net/http"
	"strconv"
	"strings"

	"studsphere/backend/internal/shared/httpx"
	"studsphere/backend/internal/shared/response"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

// ReportReasons is the closed set the viewer offers; anything else is a 400.
var ReportReasons = map[string]bool{
	"Wrong or misleading content":      true,
	"Not the document it claims to be": true,
	"Copyright or ownership problem":   true,
	"Poor quality or unreadable scan":  true,
	"Something else":                   true,
}

const maxReportDetails = 300

type reportRequest struct {
	Reason  string `json:"reason"`
	Details string `json:"details"`
}

// ReportResource files (or updates) the caller's report on a published
// resource. Auth is required to stop drive-by spam; the reporter is never
// shown to other students.
func (h *Handler) ReportResource(c *gin.Context) {
	userID, ok := httpx.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "Authentication required")
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(c, http.StatusBadRequest, "Invalid resource ID")
		return
	}
	var req reportRequest
	if err := c.ShouldBindJSON(&req); err != nil || !ReportReasons[req.Reason] {
		response.Error(c, http.StatusBadRequest, "Choose a valid reason")
		return
	}
	details := strings.TrimSpace(req.Details)
	if r := []rune(details); len(r) > maxReportDetails {
		details = string(r[:maxReportDetails])
	}
	if _, err := h.service.GetPublishedResource(uint(id)); err != nil {
		response.Error(c, http.StatusNotFound, "Resource not found")
		return
	}
	if err := h.service.repo.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "resource_id"}, {Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"reason", "details", "reviewed_at"}),
	}).Table("study_resource_reports").Create(map[string]any{
		"resource_id": id, "user_id": userID, "reason": req.Reason, "details": details, "reviewed_at": nil,
	}).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Could not save the report")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Report received"})
}
