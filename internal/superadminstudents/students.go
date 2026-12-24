// Package superadminstudents is the superadmin's student management: the
// directory, document verification, reports, moderation and messaging. It also
// owns the rule behind the blue tick.
package superadminstudents

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"log"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"studsphere/backend/internal/auth"
	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
	"studsphere/backend/internal/studentdashboard"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// requiredDocs must be verified for the tick. Any other uploaded slot must not
// be pending or rejected.
var requiredDocs = []string{"id", "see"}

var docLabels = map[string]string{"id": "Citizenship or National ID", "see": "SEE Marksheet", "hs": "Grade 12 Transcript", "char": "Character Certificate", "photo": "Passport-size Photo"}

var slots = []string{"id", "see", "hs", "char", "photo"}

// Note is an admin-only note about a student.
type Note struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	StudentID uint      `gorm:"index;not null" json:"-"`
	Author    string    `json:"by"`
	Text      string    `gorm:"type:text;not null" json:"text"`
}

func (Note) TableName() string { return "student_admin_notes" }

// Warning is a warning sent to a student.
type Warning struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	StudentID uint      `gorm:"index;not null" json:"-"`
	Author    string    `json:"by"`
	Reason    string    `gorm:"not null" json:"reason"`
	Body      string    `gorm:"type:text" json:"body"`
}

func (Warning) TableName() string { return "student_warnings" }

// Message is one email or notification sent, or scheduled, to students.
type Message struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	Kind       string    `gorm:"not null" json:"kind"` // email | notification
	Title      string    `gorm:"not null" json:"title"`
	Body       string    `gorm:"type:text;not null" json:"body"`
	Link       string    `json:"link"`
	Audience   string    `json:"audience"`
	IDs        []uint    `gorm:"serializer:json;type:text" json:"-"`
	Recipients int       `json:"recipients"`
	SkipOptOut bool      `json:"-"`
	SendAt     time.Time `gorm:"index" json:"send_at"`
	Status     string    `gorm:"index;not null" json:"status"` // Scheduled | Sending | Sent | Cancelled
}

func (Message) TableName() string { return "student_messages" }

// Deps are the things this package calls but does not own.
type Deps struct {
	Notifier notification.Notifier
	// SendEmail queues an email; nil or an error means email is unavailable.
	SendEmail func(to, subject, html string) error
	// EmailOff reports that the student turned emails off.
	EmailOff func(userID uint) bool
	// OpenDocument streams a student's private document.
	OpenDocument func(docID, userID uint) (*auth.ProfileDocument, io.ReadCloser, int64, error)
}

type Handler struct {
	db   *gorm.DB
	deps Deps
}

func NewHandler(db *gorm.DB, deps Deps) *Handler { return &Handler{db: db, deps: deps} }

func (h *Handler) RegisterRoutes(r *gin.Engine, authMW, roleMW gin.HandlerFunc) {
	// Public: names carry a tick wherever anyone can see them. IDs only.
	r.GET("/api/v1/verified-students", h.verified)

	g := r.Group("/api/v1/superadmin/students", authMW, roleMW)
	g.GET("", h.list)
	g.GET("/:id", h.detail)
	g.GET("/:id/documents/:docId", h.document)
	g.POST("/:id/documents/review", h.review)
	g.POST("/:id/reports/dismiss", h.dismiss)
	g.POST("/:id/notes", h.addNote)
	g.POST("/:id/lift", h.lift)
	g.POST("/warn", h.warn)
	g.POST("/suspend", h.suspend)
	g.POST("/delete", h.remove)
	g.GET("/messages", h.messages)
	g.POST("/messages", h.send)
	g.DELETE("/messages/:id", h.cancel)
}

type Doc struct {
	ID       uint   `json:"id"`
	FileName string `json:"file_name"`
	Status   string `json:"status"`
}

type Report struct {
	ID        uint      `json:"id"`
	Source    string    `json:"source"` // feed | notes
	Reason    string    `json:"reason"`
	Detail    string    `json:"detail"`
	Where     string    `json:"where"`
	By        string    `json:"by"`
	CreatedAt time.Time `json:"created_at"`
	Open      bool      `json:"open"`
	author    uint
}

type Student struct {
	ID             uint           `json:"id"`
	FirstName      string         `json:"first_name"`
	LastName       string         `json:"last_name"`
	Email          string         `json:"email"`
	Phone          string         `json:"phone"`
	ImageURL       string         `json:"image_url"`
	Status         string         `json:"status"`
	SuspendedUntil *time.Time     `json:"suspended_until"`
	JoinedAt       time.Time      `json:"joined_at"`
	LastLoginAt    *time.Time     `json:"last_login_at"`
	Completion     int            `json:"completion"`
	Verified       bool           `json:"verified"`
	Level          string         `json:"level"`
	Programme      string         `json:"programme"`
	Institution    string         `json:"institution"`
	Province       string         `json:"province"`
	District       string         `json:"district"`
	Docs           map[string]Doc `json:"docs"`
	Reports        []Report       `json:"reports"`
	Warnings       int            `json:"warnings"`
}

// isVerified is the blue tick: a complete profile and verified documents.
func isVerified(completion int, docs map[string]Doc) bool {
	if completion < 100 {
		return false
	}
	for _, slot := range requiredDocs {
		if docs[slot].Status != "verified" {
			return false
		}
	}
	for _, d := range docs {
		if d.Status != "verified" {
			return false
		}
	}
	return true
}

// load builds the rows for the given students, or all of them when ids is nil.
// shortcut: the whole directory in one response; page it server-side past a few thousand students.
func (h *Handler) load(ids []uint) ([]Student, error) {
	q := h.db.Where("role = ?", "student")
	if ids != nil {
		q = q.Where("id IN ?", ids)
	}
	var users []auth.User
	if err := q.Order("created_at DESC").Find(&users).Error; err != nil {
		return nil, err
	}
	ids = make([]uint, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	var edu []auth.EducationEntry
	var docs []auth.ProfileDocument
	var warnings []Warning
	if err := h.db.Where("user_id IN ?", ids).Order("id").Find(&edu).Error; err != nil {
		return nil, err
	}
	if err := h.db.Where("user_id IN ? AND type IN ?", ids, slots).Find(&docs).Error; err != nil {
		return nil, err
	}
	if err := h.db.Where("student_id IN ?", ids).Find(&warnings).Error; err != nil {
		return nil, err
	}
	reports, err := h.reports(ids)
	if err != nil {
		return nil, err
	}

	out := make([]Student, len(users))
	at := map[uint]*Student{}
	eduCount := map[uint]int64{}
	for i, u := range users {
		out[i] = Student{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, Phone: u.Phone, ImageURL: u.ImageURL,
			Status: u.Status, SuspendedUntil: u.SuspendedUntil, JoinedAt: u.CreatedAt, LastLoginAt: u.LastLoginAt,
			Docs: map[string]Doc{}, Reports: []Report{}}
		var addr struct{ Province, District string }
		_ = json.Unmarshal([]byte(u.Address), &addr)
		out[i].Province, out[i].District = addr.Province, addr.District
		at[u.ID] = &out[i]
	}
	// Ascending by id, so the newest entry wins.
	for _, e := range edu {
		s := at[e.UserID]
		s.Level, s.Programme, s.Institution = e.Level, e.Stream, e.InstitutionName
		eduCount[e.UserID]++
	}
	for _, d := range docs {
		at[d.UserID].Docs[d.Type] = Doc{ID: d.ID, FileName: d.FileName, Status: d.Status}
	}
	for _, w := range warnings {
		at[w.StudentID].Warnings++
	}
	for _, r := range reports {
		if s := at[r.author]; s != nil && r.Open {
			s.Reports = append(s.Reports, r)
		}
	}
	for i := range users {
		out[i].Completion = studentdashboard.ProfileCompletion(&users[i], eduCount[users[i].ID])
		out[i].Verified = isVerified(out[i].Completion, out[i].Docs)
	}
	return out, nil
}

// reports are the campus feed and study note reports against these authors.
func (h *Handler) reports(authors []uint) ([]Report, error) {
	type row struct {
		ID         uint
		Author     uint
		Reason     string
		Detail     string
		Title      string
		FirstName  string
		LastName   string
		CreatedAt  time.Time
		ReviewedAt *time.Time
	}
	var out []Report
	for source, query := range map[string]string{
		"feed": `SELECT r.id, p.user_id AS author, r.reasons AS reason, r.other_text AS detail, p.title, u.first_name, u.last_name, r.created_at, r.reviewed_at
			FROM forum_reports r JOIN forum_posts p ON p.id = r.post_id AND p.deleted_at IS NULL
			LEFT JOIN users u ON u.id = r.user_id WHERE p.user_id IN ?`,
		"notes": `SELECT r.id, s.uploaded_by AS author, r.reason, r.details AS detail, s.title, u.first_name, u.last_name, r.created_at, r.reviewed_at
			FROM study_resource_reports r JOIN study_resources s ON s.id = r.resource_id AND s.deleted_at IS NULL
			LEFT JOIN users u ON u.id = r.user_id WHERE s.uploaded_by IN ?`,
	} {
		// The Postgres-only migration creates this table; a SQLite fallback has none.
		if source == "notes" && !h.db.Migrator().HasTable("study_resource_reports") {
			continue
		}
		var rows []row
		if err := h.db.Raw(query, authors).Scan(&rows).Error; err != nil {
			return nil, err
		}
		where := map[string]string{"feed": "Campus feed post", "notes": "Study note"}[source]
		for _, r := range rows {
			out = append(out, Report{ID: r.ID, Source: source, Reason: r.Reason, Detail: r.Detail,
				Where: where + " “" + r.Title + "”", By: strings.TrimSpace(r.FirstName + " " + r.LastName),
				CreatedAt: r.CreatedAt, Open: r.ReviewedAt == nil, author: r.Author})
		}
	}
	return out, nil
}

// VerifiedIDs are the students who currently have the blue tick. It is computed,
// not stored, so editing a profile or replacing a document takes effect at once.
// shortcut: every verified id; look up by id once there are tens of thousands.
func (h *Handler) VerifiedIDs() ([]uint, error) {
	var candidates []uint
	if err := h.db.Model(&auth.ProfileDocument{}).Where("status = ? AND type IN ?", "verified", requiredDocs).
		Distinct().Pluck("user_id", &candidates).Error; err != nil {
		return nil, err
	}
	out := []uint{}
	if len(candidates) == 0 {
		return out, nil
	}
	students, err := h.load(candidates)
	if err != nil {
		return nil, err
	}
	for _, s := range students {
		if s.Verified {
			out = append(out, s.ID)
		}
	}
	return out, nil
}

func fail(c *gin.Context, err error) {
	log.Printf("superadminstudents: %v", err)
	response.Error(c, http.StatusInternalServerError, "Something went wrong. Please try again.")
}

func ok(c *gin.Context, data any) { response.Success(c, http.StatusOK, "OK", data) }

func (h *Handler) verified(c *gin.Context) {
	ids, err := h.VerifiedIDs()
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	ok(c, ids)
}

func (h *Handler) list(c *gin.Context) {
	students, err := h.load(nil)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, students)
}

// student resolves :id to a student account, or writes the 404.
func (h *Handler) student(c *gin.Context) (*auth.User, bool) {
	var u auth.User
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || h.db.Where("role = ?", "student").First(&u, id).Error != nil {
		response.Error(c, http.StatusNotFound, "Student not found")
		return nil, false
	}
	return &u, true
}

func (h *Handler) detail(c *gin.Context) {
	u, found := h.student(c)
	if !found {
		return
	}
	rows, err := h.load([]uint{u.ID})
	if err != nil || len(rows) != 1 {
		fail(c, err)
		return
	}
	// The row only carries open reports; the profile shows the history too.
	reports, err := h.reports([]uint{u.ID})
	if err != nil {
		fail(c, err)
		return
	}
	rows[0].Reports = append([]Report{}, reports...)
	education := []auth.EducationEntry{}
	notes := []Note{}
	warnings := []Warning{}
	activity := []struct {
		Title     string    `json:"title"`
		Kind      string    `json:"kind"`
		CreatedAt time.Time `json:"created_at"`
	}{}
	for _, err := range []error{
		h.db.Where("user_id = ?", u.ID).Order("id DESC").Find(&education).Error,
		h.db.Where("student_id = ?", u.ID).Order("id DESC").Find(&notes).Error,
		h.db.Where("student_id = ?", u.ID).Order("id DESC").Find(&warnings).Error,
		h.db.Raw(`SELECT title, 'Campus feed post' AS kind, created_at FROM forum_posts WHERE user_id = ? AND deleted_at IS NULL
			UNION ALL SELECT title, 'Study note upload', created_at FROM study_resources WHERE uploaded_by = ? AND deleted_at IS NULL
			UNION ALL SELECT file_name, 'Document upload', created_at FROM profile_documents WHERE user_id = ? AND deleted_at IS NULL
			ORDER BY created_at DESC LIMIT 20`, u.ID, u.ID, u.ID).Scan(&activity).Error,
	} {
		if err != nil {
			fail(c, err)
			return
		}
	}
	ok(c, gin.H{"student": rows[0], "date_of_birth": u.DateOfBirth, "gender": u.Gender, "nationality": u.Nationality,
		"bio": u.Bio, "preferences": u.Preferences, "education": education, "notes": notes, "warnings": warnings, "activity": activity})
}

func (h *Handler) document(c *gin.Context) {
	u, found := h.student(c)
	if !found {
		return
	}
	docID, _ := strconv.ParseUint(c.Param("docId"), 10, 64)
	doc, rc, size, err := h.deps.OpenDocument(uint(docID), u.ID)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Document not found")
		return
	}
	defer rc.Close()
	contentType := mime.TypeByExtension(strings.ToLower(path.Ext(doc.URL)))
	if contentType != "application/pdf" && !strings.HasPrefix(contentType, "image/") {
		contentType = "application/octet-stream"
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.DataFromReader(http.StatusOK, size, contentType, rc, nil)
}

// notify sends an in-app notification; a failure is logged, the action stands.
func (h *Handler) notify(userID uint, title, body, link string) {
	if link == "" {
		link = "/user/dashboard"
	}
	if err := h.deps.Notifier.Notify(context.Background(), notification.NotifyRequest{
		EventKey:   notification.EventSystemAnnouncement,
		Recipients: []notification.Ref{{Type: "user", ID: userID}},
		Data:       map[string]any{"title": title, "body": body, "link": link},
	}); err != nil {
		log.Printf("superadminstudents: notify %d: %v", userID, err)
	}
}

func (h *Handler) email(to, subject, body string) error {
	if h.deps.SendEmail == nil {
		return errors.New("email is not configured")
	}
	return h.deps.SendEmail(to, subject, `<div style="white-space:pre-wrap;font-family:sans-serif">`+html.EscapeString(body)+`</div>`)
}

// review verifies or rejects documents: one by id, or every pending one.
func (h *Handler) review(c *gin.Context) {
	u, found := h.student(c)
	if !found {
		return
	}
	var in struct {
		DocID   uint `json:"doc_id"`
		Approve bool `json:"approve"`
	}
	if c.ShouldBindJSON(&in) != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request")
		return
	}
	q := h.db.Where("user_id = ? AND type IN ?", u.ID, slots)
	if in.DocID != 0 {
		q = q.Where("id = ?", in.DocID)
	} else {
		q = q.Where("status = ?", "pending")
	}
	var docs []auth.ProfileDocument
	if err := q.Find(&docs).Error; err != nil {
		fail(c, err)
		return
	}
	if len(docs) == 0 {
		response.Error(c, http.StatusNotFound, "No document to review")
		return
	}
	status := "rejected"
	if in.Approve {
		status = "verified"
	}
	ids, names := []uint{}, []string{}
	for _, d := range docs {
		ids = append(ids, d.ID)
		names = append(names, docLabels[d.Type])
	}
	if err := h.db.Model(&auth.ProfileDocument{}).Where("id IN ?", ids).Update("status", status).Error; err != nil {
		fail(c, err)
		return
	}
	if in.Approve {
		h.notify(u.ID, "Documents verified", strings.Join(names, ", ")+" verified.", "")
	} else {
		h.notify(u.ID, "Please upload again", "We could not verify: "+strings.Join(names, ", ")+". Upload a clearer copy from your profile.", "")
	}
	ok(c, nil)
}

func markReviewed(db *gorm.DB, ids []uint) error {
	now := time.Now()
	if err := db.Exec(`UPDATE forum_reports SET reviewed_at = ? WHERE reviewed_at IS NULL AND post_id IN (SELECT id FROM forum_posts WHERE user_id IN ?)`, now, ids).Error; err != nil {
		return err
	}
	if !db.Migrator().HasTable("study_resource_reports") {
		return nil
	}
	return db.Exec(`UPDATE study_resource_reports SET reviewed_at = ? WHERE reviewed_at IS NULL AND resource_id IN (SELECT id FROM study_resources WHERE uploaded_by IN ?)`, now, ids).Error
}

func (h *Handler) dismiss(c *gin.Context) {
	u, found := h.student(c)
	if !found {
		return
	}
	if err := markReviewed(h.db, []uint{u.ID}); err != nil {
		fail(c, err)
		return
	}
	ok(c, nil)
}

func author(c *gin.Context) string {
	if email := c.GetString("user_email"); email != "" {
		return email
	}
	return "Super Admin"
}

func (h *Handler) addNote(c *gin.Context) {
	u, found := h.student(c)
	if !found {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	text := ""
	if c.ShouldBindJSON(&in) == nil {
		text = strings.TrimSpace(in.Text)
	}
	if text == "" || len([]rune(text)) > 2000 {
		response.Error(c, http.StatusBadRequest, "Write a note of up to 2000 characters")
		return
	}
	if err := h.db.Create(&Note{StudentID: u.ID, Author: author(c), Text: text}).Error; err != nil {
		fail(c, err)
		return
	}
	ok(c, nil)
}

type targets struct {
	IDs    []uint `json:"ids"`
	Reason string `json:"reason"`
	Body   string `json:"body"`
	Days   int    `json:"days"` // 0 = permanent
}

// bind reads a bulk action and resolves it to student accounts only.
func (h *Handler) bind(c *gin.Context) (targets, []auth.User, bool) {
	var in targets
	var users []auth.User
	if c.ShouldBindJSON(&in) != nil || len(in.IDs) == 0 || strings.TrimSpace(in.Reason) == "" {
		response.Error(c, http.StatusBadRequest, "Choose students and a reason")
		return in, nil, false
	}
	if err := h.db.Where("role = ? AND id IN ?", "student", in.IDs).Find(&users).Error; err != nil {
		fail(c, err)
		return in, nil, false
	}
	if len(users) == 0 {
		response.Error(c, http.StatusNotFound, "Student not found")
		return in, nil, false
	}
	in.IDs = in.IDs[:0]
	for _, u := range users {
		in.IDs = append(in.IDs, u.ID)
	}
	return in, users, true
}

func (h *Handler) warn(c *gin.Context) {
	in, users, found := h.bind(c)
	if !found {
		return
	}
	if len([]rune(strings.TrimSpace(in.Body))) < 10 {
		response.Error(c, http.StatusBadRequest, "Write at least 10 characters")
		return
	}
	err := h.db.Transaction(func(tx *gorm.DB) error {
		for _, u := range users {
			if err := tx.Create(&Warning{StudentID: u.ID, Author: author(c), Reason: in.Reason, Body: in.Body}).Error; err != nil {
				return err
			}
		}
		return markReviewed(tx, in.IDs)
	})
	if err != nil {
		fail(c, err)
		return
	}
	for _, u := range users {
		h.notify(u.ID, "Warning: "+in.Reason, in.Body, "")
		if err := h.email(u.Email, "Warning: "+in.Reason, in.Body); err != nil {
			log.Printf("superadminstudents: warning email %d: %v", u.ID, err)
		}
	}
	ok(c, nil)
}

func (h *Handler) suspend(c *gin.Context) {
	in, users, found := h.bind(c)
	if !found {
		return
	}
	if in.Days < 0 || in.Days > 3650 {
		response.Error(c, http.StatusBadRequest, "Invalid duration")
		return
	}
	var until *time.Time
	if in.Days > 0 {
		t := time.Now().AddDate(0, 0, in.Days)
		until = &t
	}
	err := h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&auth.User{}).Where("id IN ?", in.IDs).Updates(map[string]any{"status": "suspended", "suspended_until": until}).Error; err != nil {
			return err
		}
		return markReviewed(tx, in.IDs)
	})
	if err != nil {
		fail(c, err)
		return
	}
	for _, u := range users {
		if err := h.deps.Notifier.Notify(context.Background(), notification.NotifyRequest{
			EventKey: notification.EventAccountSuspended, Recipients: []notification.Ref{{Type: "user", ID: u.ID}},
		}); err != nil {
			log.Printf("superadminstudents: notify %d: %v", u.ID, err)
		}
	}
	ok(c, nil)
}

func (h *Handler) activate(q *gorm.DB) error {
	return q.Model(&auth.User{}).Where("role = ? AND status = ?", "student", "suspended").
		Updates(map[string]any{"status": "active", "suspended_until": nil}).Error
}

func (h *Handler) lift(c *gin.Context) {
	u, found := h.student(c)
	if !found {
		return
	}
	if err := h.activate(h.db.Where("id = ?", u.ID)); err != nil {
		fail(c, err)
		return
	}
	ok(c, nil)
}

// remove soft-deletes, so an accidental delete can be undone in the database.
func (h *Handler) remove(c *gin.Context) {
	in, _, found := h.bind(c)
	if !found {
		return
	}
	if err := h.db.Where("id IN ?", in.IDs).Delete(&auth.User{}).Error; err != nil {
		fail(c, err)
		return
	}
	log.Printf("superadminstudents: %s deleted students %v (%s)", author(c), in.IDs, in.Reason)
	ok(c, nil)
}

func (h *Handler) messages(c *gin.Context) {
	out := []Message{}
	if err := h.db.Order("id DESC").Limit(200).Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	ok(c, out)
}

func (h *Handler) send(c *gin.Context) {
	var in struct {
		Kind       string     `json:"kind"`
		IDs        []uint     `json:"ids"`
		Title      string     `json:"title"`
		Body       string     `json:"body"`
		Link       string     `json:"link"`
		Audience   string     `json:"audience"`
		SkipOptOut bool       `json:"skip_opt_out"`
		SendAt     *time.Time `json:"send_at"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Kind != "email" && in.Kind != "notification") {
		response.Error(c, http.StatusBadRequest, "Invalid request")
		return
	}
	in.Title, in.Body = strings.TrimSpace(in.Title), strings.TrimSpace(in.Body)
	switch {
	case in.Title == "" || len([]rune(in.Title)) > 200:
		response.Error(c, http.StatusBadRequest, "Add a title of up to 200 characters")
		return
	case len([]rune(in.Body)) < 10 || len([]rune(in.Body)) > 5000:
		response.Error(c, http.StatusBadRequest, "Write between 10 and 5000 characters")
		return
	case in.Link != "" && (!strings.HasPrefix(in.Link, "/") || strings.HasPrefix(in.Link, "//")):
		response.Error(c, http.StatusBadRequest, "The link must be a page on this site")
		return
	case in.Kind == "email" && h.deps.SendEmail == nil:
		response.Error(c, http.StatusServiceUnavailable, "Email is not configured")
		return
	}
	var ids []uint
	if err := h.db.Model(&auth.User{}).Where("role = ? AND id IN ?", "student", in.IDs).Pluck("id", &ids).Error; err != nil {
		fail(c, err)
		return
	}
	if len(ids) == 0 {
		response.Error(c, http.StatusBadRequest, "No students to send to")
		return
	}
	m := Message{Kind: in.Kind, Title: in.Title, Body: in.Body, Link: in.Link, Audience: in.Audience, IDs: ids,
		Recipients: len(ids), SkipOptOut: in.SkipOptOut, SendAt: time.Now(), Status: "Scheduled"}
	later := in.SendAt != nil && in.SendAt.After(m.SendAt)
	if later {
		m.SendAt = *in.SendAt
	}
	if err := h.db.Create(&m).Error; err != nil {
		fail(c, err)
		return
	}
	if !later {
		h.deliver(&m)
	}
	ok(c, m)
}

// deliver claims a scheduled message and sends it, so it goes out once.
func (h *Handler) deliver(m *Message) {
	claim := h.db.Model(&Message{}).Where("id = ? AND status = ?", m.ID, "Scheduled").Update("status", "Sending")
	if claim.Error != nil || claim.RowsAffected != 1 {
		return
	}
	var users []auth.User
	if err := h.db.Where("role = ? AND id IN ?", "student", m.IDs).Find(&users).Error; err != nil {
		log.Printf("superadminstudents: message %d: %v", m.ID, err)
		h.db.Model(&Message{}).Where("id = ?", m.ID).Update("status", "Scheduled")
		return
	}
	sent := 0
	for _, u := range users {
		fill := strings.NewReplacer("{first_name}", u.FirstName).Replace
		if m.Kind == "notification" {
			h.notify(u.ID, fill(m.Title), fill(m.Body), m.Link)
		} else if m.SkipOptOut && h.deps.EmailOff != nil && h.deps.EmailOff(u.ID) {
			continue
		} else if err := h.email(u.Email, fill(m.Title), fill(m.Body)); err != nil {
			log.Printf("superadminstudents: email %d: %v", u.ID, err)
			continue
		}
		sent++
	}
	m.Status, m.Recipients = "Sent", sent
	h.db.Model(&Message{}).Where("id = ?", m.ID).Updates(map[string]any{"status": m.Status, "recipients": sent})
}

func (h *Handler) cancel(c *gin.Context) {
	res := h.db.Model(&Message{}).Where("id = ? AND status = ?", c.Param("id"), "Scheduled").Update("status", "Cancelled")
	if res.Error != nil {
		fail(c, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		response.Error(c, http.StatusConflict, "That message is no longer scheduled")
		return
	}
	ok(c, nil)
}

// tick sends due messages and ends suspensions that have run out.
func (h *Handler) tick(now time.Time) {
	var due []Message
	if err := h.db.Where("status = ? AND send_at <= ?", "Scheduled", now).Find(&due).Error; err != nil {
		log.Printf("superadminstudents: due messages: %v", err)
	}
	for i := range due {
		h.deliver(&due[i])
	}
	if err := h.activate(h.db.Where("suspended_until <= ?", now)); err != nil {
		log.Printf("superadminstudents: expired suspensions: %v", err)
	}
}

// StartWorker runs tick on an interval; the returned func stops it.
func (h *Handler) StartWorker(interval time.Duration) func() {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case now := <-t.C:
				h.tick(now)
			}
		}
	}()
	return func() { close(done) }
}
