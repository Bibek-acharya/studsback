package studentdashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
)

// The student's own applications, college and scholarship together, for the
// My Applications page. The two live in different tables owned by different
// modules, so this reads them with plain queries rather than importing both.

type ApplicationDocument struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type StudentApplication struct {
	ID            uint                  `json:"id"`
	Kind          string                `json:"kind"`
	Title         string                `json:"title"`
	Organisation  string                `json:"organisation"`
	Subtitle      string                `json:"subtitle"`
	AppliedAt     time.Time             `json:"applied_at"`
	Reference     string                `json:"reference"`
	Status        string                `json:"status"`
	Stage         int                   `json:"stage"`
	Statement     string                `json:"statement"`
	Documents     []ApplicationDocument `json:"documents"`
	InstitutionID *uint                 `json:"institution_id"`
	CanWithdraw   bool                  `json:"can_withdraw"`
	Paid          bool                  `json:"paid"`
}

func applicationStage(status string) int {
	switch strings.ToLower(status) {
	case "under_review", "reviewing":
		return 1
	case "shortlisted", "interview", "waitlisted":
		return 2
	case "approved", "accepted", "rejected":
		return 3
	}
	return 0
}

// closedStatuses are the ones an application cannot be withdrawn from.
var closedStatuses = []string{"approved", "accepted", "rejected", "withdrawn"}

func canWithdraw(status string) bool {
	for _, s := range closedStatuses {
		if strings.EqualFold(s, status) {
			return false
		}
	}
	return true
}

// parseApplicationDocuments accepts both shapes stored in the documents
// column: an object of label to URL, or an array of objects with a name and URL.
func parseApplicationDocuments(raw []byte) []ApplicationDocument {
	docs := []ApplicationDocument{}
	var byLabel map[string]any
	if json.Unmarshal(raw, &byLabel) == nil {
		for label, v := range byLabel {
			if url, ok := v.(string); ok && url != "" {
				docs = append(docs, ApplicationDocument{Label: label, URL: url})
			}
		}
		sort.Slice(docs, func(i, j int) bool { return docs[i].Label < docs[j].Label })
		return docs
	}
	var list []map[string]any
	if json.Unmarshal(raw, &list) == nil {
		for _, item := range list {
			first := func(keys ...string) string {
				for _, k := range keys {
					if s, ok := item[k].(string); ok && s != "" {
						return s
					}
				}
				return ""
			}
			label := first("label", "name", "type", "title")
			if label == "" {
				label = "Document"
			}
			if url := first("url", "file_url", "path", "file"); url != "" {
				docs = append(docs, ApplicationDocument{Label: label, URL: url})
			}
		}
	}
	return docs
}

type ApplicationsHandler struct {
	db       *gorm.DB
	notifier notification.Notifier
}

func NewApplicationsHandler(db *gorm.DB, notifier notification.Notifier) *ApplicationsHandler {
	return &ApplicationsHandler{db: db, notifier: notifier}
}

func requireStudentAccount(c *gin.Context) {
	role := strings.ToLower(strings.TrimSpace(c.GetString("user_role")))
	id, _ := c.Get("user_id")
	uid, _ := id.(uint)
	kind, _, ok := notification.ResolveAccount(role, uid, 0)
	// "user" is the role older student tokens carry.
	if role == "user" {
		kind, ok = "user", true
	}
	if !ok || kind != "user" || uid == 0 {
		response.Error(c, http.StatusForbidden, "This is available to student accounts only")
		c.Abort()
		return
	}
	c.Next()
}

func RegisterApplicationRoutes(r *gin.Engine, authMW gin.HandlerFunc, h *ApplicationsHandler) {
	g := r.Group("/api/v1/me/applications", authMW, requireStudentAccount)
	g.GET("", h.List)
	g.POST("/:kind/:id/withdraw", h.Withdraw)
}

func (h *ApplicationsHandler) List(c *gin.Context) {
	uid := c.GetUint("user_id")
	apps := []StudentApplication{}

	var admissions []struct {
		ID            uint
		CreatedAt     time.Time
		ProgramName   string
		ProgramLevel  string
		Statement     *string
		Documents     []byte
		Status        string
		College       *string
		InstitutionID *uint
	}
	err := h.db.Raw(`
		SELECT a.id, a.created_at, a.program_name, a.program_level, a.statement, a.documents, a.status,
		       c.name AS college,
		       (SELECT MIN(iu.id) FROM institution_users iu
		         WHERE iu.college_id = a.college_id AND iu.status = 'approved' AND iu.deleted_at IS NULL) AS institution_id
		  FROM admissions a LEFT JOIN colleges c ON c.id = a.college_id
		 WHERE a.user_id = ? AND a.deleted_at IS NULL`, uid).Scan(&admissions).Error
	if err != nil {
		h.fail(c, err)
		return
	}
	for _, a := range admissions {
		app := StudentApplication{
			ID: a.ID, Kind: "college", Title: a.ProgramName, Subtitle: a.ProgramLevel,
			AppliedAt: a.CreatedAt, Reference: fmt.Sprintf("APP-%d", a.ID), Status: a.Status,
			Stage: applicationStage(a.Status), Documents: parseApplicationDocuments(a.Documents),
			InstitutionID: a.InstitutionID, CanWithdraw: canWithdraw(a.Status),
		}
		if a.College != nil {
			app.Organisation = *a.College
		}
		if a.Statement != nil {
			app.Statement = *a.Statement
		}
		apps = append(apps, app)
	}

	var scholarships []struct {
		ID                uint
		CreatedAt         time.Time
		PersonalStatement *string
		Documents         []byte
		RollNumber        *string
		Status            string
		Title             *string
		Provider          *string
		Paid              bool
	}
	err = h.db.Raw(`
		SELECT sa.id, sa.created_at, sa.personal_statement, sa.documents, sa.roll_number, sa.status,
		       s.title, s.provider,
		       EXISTS (SELECT 1 FROM scholarship_payments p
		                WHERE p.application_id = sa.id AND p.status IN ('completed', 'approved')) AS paid
		  FROM scholarship_applications sa LEFT JOIN scholarships s ON s.id = sa.scholarship_id
		 WHERE sa.user_id = ? AND sa.deleted_at IS NULL`, uid).Scan(&scholarships).Error
	if err != nil {
		h.fail(c, err)
		return
	}
	for _, s := range scholarships {
		app := StudentApplication{
			ID: s.ID, Kind: "scholarship", Title: "Scholarship application", Subtitle: "Scholarship",
			AppliedAt: s.CreatedAt, Reference: fmt.Sprintf("SCH-%d", s.ID), Status: s.Status,
			Stage: applicationStage(s.Status), Documents: parseApplicationDocuments(s.Documents),
			CanWithdraw: canWithdraw(s.Status), Paid: s.Paid,
		}
		if s.Title != nil && *s.Title != "" {
			app.Title = *s.Title
		}
		if s.Provider != nil {
			app.Organisation = *s.Provider
		}
		if s.PersonalStatement != nil {
			app.Statement = *s.PersonalStatement
		}
		if s.RollNumber != nil && *s.RollNumber != "" {
			app.Reference = *s.RollNumber
		}
		apps = append(apps, app)
	}

	sort.SliceStable(apps, func(i, j int) bool { return apps[i].AppliedAt.After(apps[j].AppliedAt) })
	response.Success(c, http.StatusOK, "Applications retrieved", gin.H{"applications": apps})
}

func (h *ApplicationsHandler) Withdraw(c *gin.Context) {
	uid := c.GetUint("user_id")
	table, ok := map[string]string{"college": "admissions", "scholarship": "scholarship_applications"}[c.Param("kind")]
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if !ok || err != nil {
		response.Error(c, http.StatusNotFound, "Application not found")
		return
	}

	// One conditional update, so a decision recorded a moment earlier wins.
	res := h.db.Exec(`UPDATE `+table+` SET status = 'withdrawn'
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL AND LOWER(status) NOT IN ?`, id, uid, closedStatuses)
	if res.Error != nil {
		h.fail(c, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		var n int64
		if err := h.db.Raw(`SELECT COUNT(*) FROM `+table+` WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, id, uid).Scan(&n).Error; err != nil {
			h.fail(c, err)
			return
		}
		if n == 0 {
			response.Error(c, http.StatusNotFound, "Application not found")
			return
		}
		response.Error(c, http.StatusConflict, "This application can no longer be withdrawn")
		return
	}

	if table == "admissions" && h.notifier != nil {
		var row struct {
			Program string
			ID      uint
		}
		h.db.Raw(`SELECT a.program_name AS program, iu.id FROM admissions a
			JOIN institution_users iu ON iu.college_id = a.college_id AND iu.status = 'approved' AND iu.deleted_at IS NULL
			WHERE a.id = ? ORDER BY iu.id LIMIT 1`, id).Scan(&row)
		if row.ID != 0 {
			if err := h.notifier.Notify(context.Background(), notification.NotifyRequest{
				EventKey:   notification.EventApplicationWithdrawn,
				Recipients: []notification.Ref{{Type: "institution", ID: row.ID}},
				Data:       map[string]any{"program": row.Program},
			}); err != nil {
				log.Printf("studentdashboard: withdraw notification for application %d failed: %v", id, err)
			}
		}
	}
	response.Success(c, http.StatusOK, "Application withdrawn", gin.H{})
}

func (h *ApplicationsHandler) fail(c *gin.Context, err error) {
	log.Printf("studentdashboard: applications request failed: %v", err)
	response.Error(c, http.StatusInternalServerError, "Something went wrong, please try again")
}
