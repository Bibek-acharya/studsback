package counselling

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
)

// CounsellingInvitation is a session a college offers to students who have
// been in touch with it. StudentID nil means it is open to all of them, up to
// Seats; otherwise it is for that one student.
//
// These are separate from institution_counselling_sessions on purpose: those
// are public, and a public query must not be able to return one of these.
type CounsellingInvitation struct {
	ID            uint `gorm:"primarykey"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
	InstitutionID uint      `gorm:"not null;index"`
	StudentID     *uint     `gorm:"index"`
	Title         string    `gorm:"type:varchar(160);not null"`
	Topic         string    `gorm:"type:varchar(120);not null;default:''"`
	StartsAt      time.Time `gorm:"not null"`
	DurationMin   int       `gorm:"not null"`
	Mode          string    `gorm:"type:varchar(20);not null"`
	MeetingLink   string    `gorm:"type:text;not null;default:''"`
	Venue         string    `gorm:"type:text;not null;default:''"`
	Description   string    `gorm:"type:text;not null;default:''"`
	Prep          string    `gorm:"type:text;not null;default:''"`
	Seats         int       `gorm:"not null"`
	Status        string    `gorm:"type:varchar(20);not null;default:'active'"`
}

type CounsellingInvitationResponse struct {
	ID              uint `gorm:"primarykey"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
	InvitationID    uint   `gorm:"not null;uniqueIndex:ux_counselling_invitation_user"`
	UserID          uint   `gorm:"not null;uniqueIndex:ux_counselling_invitation_user;index"`
	State           string `gorm:"type:varchar(20);not null"`
	CalendarEventID *uint
}

var errInvitationNotFound = &apiError{http.StatusNotFound, "Invitation not found"}

// eligibleSQL is true when the student has messaged the institution or applied
// to its college. A conversation the college started does not count, or any
// college could make any student invitable by messaging them.
const eligibleSQL = `(
	EXISTS (SELECT 1 FROM messages m JOIN conversations cv ON cv.id = m.conversation_id
	         WHERE cv.student_id = @student AND cv.institution_id = @institution
	           AND m.sender_type = 'student' AND m.sender_id = @student)
	OR EXISTS (SELECT 1 FROM admissions a JOIN institution_users iu ON iu.college_id = a.college_id
	         WHERE a.user_id = @student AND iu.id = @institution AND a.deleted_at IS NULL)
)`

func isEligible(db *gorm.DB, student, institution uint) (bool, error) {
	var ok bool
	err := db.Raw("SELECT "+eligibleSQL, map[string]any{"student": student, "institution": institution}).Scan(&ok).Error
	return ok, err
}

type InvitationsHandler struct {
	db       *gorm.DB
	notifier notification.Notifier
	now      func() time.Time
}

func NewInvitationsHandler(db *gorm.DB, notifier notification.Notifier) *InvitationsHandler {
	return &InvitationsHandler{db: db, notifier: notifier, now: time.Now}
}

func requireInstitution(c *gin.Context) {
	if roleOf(c) != "institution" || c.GetUint("user_id") == 0 {
		response.Error(c, http.StatusForbidden, "This is available to college accounts only")
		c.Abort()
		return
	}
	c.Next()
}

func RegisterInvitationRoutes(r *gin.Engine, authMW gin.HandlerFunc, h *InvitationsHandler) {
	college := r.Group("/api/v1/institution/counselling-invitations", authMW, requireInstitution)
	college.GET("", h.collegeList)
	college.POST("", h.create)
	college.POST("/:id/cancel", h.cancel)
	college.GET("/eligible-students", h.eligibleStudents)

	me := r.Group("/api/v1/me/counselling/invitations", authMW, requireStudent)
	me.GET("", h.studentList)
	me.POST("/:id/accept", h.accept)
	me.POST("/:id/decline", h.decline)
	me.POST("/:id/undo", h.undo)
}

type invitationRequest struct {
	Title       string `json:"title"`
	Topic       string `json:"topic"`
	Date        string `json:"date"`
	Time        string `json:"time"`
	Duration    int    `json:"duration"`
	Mode        string `json:"mode"`
	MeetingLink string `json:"meeting_link"`
	Venue       string `json:"venue"`
	Description string `json:"description"`
	Prep        string `json:"prep"`
	Seats       int    `json:"seats"`
	StudentID   *uint  `json:"student_id"`
}

func (h *InvitationsHandler) build(req invitationRequest, institution uint) (*CounsellingInvitation, error) {
	trim := strings.TrimSpace
	inv := &CounsellingInvitation{
		InstitutionID: institution, StudentID: req.StudentID, Title: trim(req.Title), Topic: trim(req.Topic),
		DurationMin: req.Duration, Mode: req.Mode, MeetingLink: trim(req.MeetingLink), Venue: trim(req.Venue),
		Description: trim(req.Description), Prep: trim(req.Prep), Seats: req.Seats, Status: "active",
	}
	if inv.Title == "" || utf8.RuneCountInString(inv.Title) > 160 || utf8.RuneCountInString(inv.Topic) > 120 {
		return nil, badRequest("Give the session a title of up to 160 characters")
	}
	if utf8.RuneCountInString(inv.Description) > 2000 || utf8.RuneCountInString(inv.Prep) > 1000 || utf8.RuneCountInString(inv.Venue) > 300 {
		return nil, badRequest("That is longer than this form allows")
	}
	startsAt, err := time.ParseInLocation("2006-01-02 15:04", req.Date+" "+req.Time, nepalTime)
	if err != nil {
		return nil, badRequest("Choose a date and a start time")
	}
	if !startsAt.After(h.now()) {
		return nil, badRequest("Choose a date and time in the future")
	}
	inv.StartsAt = startsAt.UTC()
	if inv.DurationMin < 10 || inv.DurationMin > 480 {
		return nil, badRequest("The session length must be between 10 minutes and 8 hours")
	}
	if !sessionModes[inv.Mode] {
		return nil, badRequest("Choose how the session will happen")
	}
	if inv.MeetingLink != "" && !validLink(inv.MeetingLink) {
		return nil, badRequest("The meeting link must start with https://")
	}
	if inv.Mode == "online" && inv.MeetingLink == "" {
		return nil, badRequest("Add the meeting link for an online session")
	}
	if inv.Mode == "in_person" && inv.Venue == "" {
		return nil, badRequest("Add the venue for an in-person session")
	}
	if req.StudentID != nil {
		ok, err := isEligible(h.db, *req.StudentID, institution)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, badRequest("You can only invite students who have messaged or applied to your college")
		}
		inv.Seats = 1
	} else if inv.Seats < 1 || inv.Seats > 1000 {
		return nil, badRequest("Set how many seats the session has")
	}
	return inv, nil
}

func (h *InvitationsHandler) eligibleIDs(institution uint) ([]uint, error) {
	var ids []uint
	err := h.db.Raw(`
		SELECT DISTINCT cv.student_id FROM conversations cv
		  JOIN messages m ON m.conversation_id = cv.id AND m.sender_type = 'student' AND m.sender_id = cv.student_id
		 WHERE cv.institution_id = ?
		UNION
		SELECT DISTINCT a.user_id FROM admissions a JOIN institution_users iu ON iu.college_id = a.college_id
		 WHERE iu.id = ? AND a.user_id IS NOT NULL AND a.deleted_at IS NULL`, institution, institution).Scan(&ids).Error
	return ids, err
}

func (h *InvitationsHandler) create(c *gin.Context) {
	institution := c.GetUint("user_id")
	var req invitationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, badRequest("Invalid request"))
		return
	}
	inv, err := h.build(req, institution)
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.db.Create(inv).Error; err != nil {
		respondError(c, err)
		return
	}
	var recipients []uint
	if inv.StudentID != nil {
		recipients = []uint{*inv.StudentID}
	} else if recipients, err = h.eligibleIDs(institution); err != nil {
		log.Printf("counselling: could not list students to notify about invitation %d: %v", inv.ID, err)
	}
	h.tell("user", recipients, notification.EventCounsellingInvitationReceived, map[string]any{"title": inv.Title})
	response.Success(c, http.StatusCreated, "Invitation sent", gin.H{"id": inv.ID})
}

type invitationView struct {
	ID          uint   `json:"id"`
	Title       string `json:"title"`
	Topic       string `json:"topic"`
	College     string `json:"college,omitempty"`
	Institution uint   `json:"institution_id"`
	Date        string `json:"date"`
	Time        string `json:"time"`
	Duration    int    `json:"duration"`
	Mode        string `json:"mode"`
	MeetingLink string `json:"meeting_link"`
	Venue       string `json:"venue"`
	Description string `json:"description"`
	Prep        string `json:"prep"`
	Seats       int    `json:"seats"`
	SeatsLeft   int    `json:"seats_left"`
	Open        bool   `json:"open"`
}

func viewOf(inv CounsellingInvitation, accepted int) invitationView {
	at := inv.StartsAt.In(nepalTime)
	return invitationView{
		ID: inv.ID, Title: inv.Title, Topic: inv.Topic, Institution: inv.InstitutionID,
		Date: at.Format("2006-01-02"), Time: at.Format("15:04"), Duration: inv.DurationMin, Mode: inv.Mode,
		MeetingLink: inv.MeetingLink, Venue: inv.Venue, Description: inv.Description, Prep: inv.Prep,
		Seats: inv.Seats, SeatsLeft: max(0, inv.Seats-accepted), Open: inv.StudentID == nil,
	}
}

func (h *InvitationsHandler) collegeList(c *gin.Context) {
	var invs []CounsellingInvitation
	if err := h.db.Where("institution_id = ?", c.GetUint("user_id")).Order("id DESC").Limit(200).Find(&invs).Error; err != nil {
		respondError(c, err)
		return
	}
	ids := make([]uint, len(invs))
	for i, inv := range invs {
		ids[i] = inv.ID
	}
	var rows []struct {
		InvitationID uint
		State        string
		FirstName    string
		LastName     string
	}
	if len(ids) > 0 {
		if err := h.db.Raw(`SELECT r.invitation_id, r.state, u.first_name, u.last_name
			FROM counselling_invitation_responses r JOIN users u ON u.id = r.user_id
			WHERE r.invitation_id IN ? ORDER BY r.id`, ids).Scan(&rows).Error; err != nil {
			respondError(c, err)
			return
		}
	}
	type reply struct {
		Name  string `json:"name"`
		State string `json:"state"`
	}
	type item struct {
		invitationView
		Status    string  `json:"status"`
		Responses []reply `json:"responses"`
	}
	out := []item{}
	for _, inv := range invs {
		replies, accepted := []reply{}, 0
		for _, r := range rows {
			if r.InvitationID != inv.ID {
				continue
			}
			replies = append(replies, reply{strings.TrimSpace(r.FirstName + " " + r.LastName), r.State})
			if r.State == "accepted" {
				accepted++
			}
		}
		out = append(out, item{viewOf(inv, accepted), inv.Status, replies})
	}
	response.Success(c, http.StatusOK, "Invitations retrieved", gin.H{"invitations": out})
}

func (h *InvitationsHandler) eligibleStudents(c *gin.Context) {
	ids, err := h.eligibleIDs(c.GetUint("user_id"))
	if err != nil {
		respondError(c, err)
		return
	}
	type student struct {
		ID   uint   `json:"id"`
		Name string `json:"name"`
	}
	out := []student{}
	if len(ids) > 0 {
		var rows []struct {
			ID                  uint
			FirstName, LastName string
		}
		if err := h.db.Raw(`SELECT id, first_name, last_name FROM users WHERE id IN ? AND deleted_at IS NULL ORDER BY first_name, last_name`, ids).Scan(&rows).Error; err != nil {
			respondError(c, err)
			return
		}
		for _, r := range rows {
			out = append(out, student{r.ID, strings.TrimSpace(r.FirstName + " " + r.LastName)})
		}
	}
	response.Success(c, http.StatusOK, "Students retrieved", gin.H{"students": out})
}

func (h *InvitationsHandler) cancel(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var inv CounsellingInvitation
	var recipients []uint
	err := h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND institution_id = ?", id, c.GetUint("user_id")).First(&inv).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errInvitationNotFound
			}
			return err
		}
		res := tx.Model(&CounsellingInvitation{}).Where("id = ? AND status = 'active'", id).Update("status", "cancelled")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return conflict("This invitation is already cancelled")
		}
		var accepted []CounsellingInvitationResponse
		if err := tx.Where("invitation_id = ? AND state = 'accepted'", id).Find(&accepted).Error; err != nil {
			return err
		}
		for _, r := range accepted {
			if err := dropCalendarEvent(tx, r.CalendarEventID, h.now()); err != nil {
				return err
			}
			recipients = append(recipients, r.UserID)
		}
		if inv.StudentID != nil && len(recipients) == 0 {
			recipients = []uint{*inv.StudentID}
		}
		return nil
	})
	if err != nil {
		respondError(c, err)
		return
	}
	h.tell("user", recipients, notification.EventCounsellingInvitationCancelled, map[string]any{"title": inv.Title})
	response.Success(c, http.StatusOK, "Invitation cancelled", gin.H{})
}

func (h *InvitationsHandler) studentList(c *gin.Context) {
	uid := c.GetUint("user_id")
	var invs []CounsellingInvitation
	// Personal invitations for this student, plus open ones from institutions
	// they have been in touch with.
	err := h.db.Raw(`
		SELECT ci.* FROM counselling_invitations ci
		 WHERE ci.status = 'active' AND ci.starts_at > @now
		   AND (ci.student_id = @student OR (ci.student_id IS NULL AND (
		        EXISTS (SELECT 1 FROM messages m JOIN conversations cv ON cv.id = m.conversation_id
		                 WHERE cv.student_id = @student AND cv.institution_id = ci.institution_id
		                   AND m.sender_type = 'student' AND m.sender_id = @student)
		        OR EXISTS (SELECT 1 FROM admissions a JOIN institution_users iu ON iu.college_id = a.college_id
		                 WHERE a.user_id = @student AND iu.id = ci.institution_id AND a.deleted_at IS NULL))))
		 ORDER BY ci.starts_at`, map[string]any{"student": uid, "now": h.now().UTC()}).Scan(&invs).Error
	if err != nil {
		respondError(c, err)
		return
	}
	type item struct {
		invitationView
		State string `json:"state"`
	}
	out := []item{}
	for _, inv := range invs {
		var accepted int64
		if err := h.db.Model(&CounsellingInvitationResponse{}).Where("invitation_id = ? AND state = 'accepted'", inv.ID).Count(&accepted).Error; err != nil {
			respondError(c, err)
			return
		}
		var mine []CounsellingInvitationResponse
		if err := h.db.Where("invitation_id = ? AND user_id = ?", inv.ID, uid).Limit(1).Find(&mine).Error; err != nil {
			respondError(c, err)
			return
		}
		v := item{viewOf(inv, int(accepted)), "pending"}
		if len(mine) > 0 {
			v.State = mine[0].State
		}
		if v.State != "accepted" {
			v.MeetingLink = ""
		}
		var name []string
		h.db.Raw(`SELECT institution_name FROM institution_users WHERE id = ?`, inv.InstitutionID).Scan(&name)
		if len(name) > 0 {
			v.College = name[0]
		}
		out = append(out, v)
	}
	response.Success(c, http.StatusOK, "Invitations retrieved", gin.H{"invitations": out})
}

// respond records the student's answer to an invitation they can see. state
// is "accepted", "declined", or "" to withdraw any earlier answer.
func (h *InvitationsHandler) respond(c *gin.Context, state string) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	uid := c.GetUint("user_id")
	var inv CounsellingInvitation
	err := h.db.Transaction(func(tx *gorm.DB) error {
		// Locking the invitation row serialises answers to it, which is what
		// makes the seat count below trustworthy.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND status = 'active'", id).First(&inv).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errInvitationNotFound
			}
			return err
		}
		if inv.StudentID != nil {
			if *inv.StudentID != uid {
				return errInvitationNotFound
			}
		} else {
			ok, err := isEligible(tx, uid, inv.InstitutionID)
			if err != nil {
				return err
			}
			if !ok {
				return errInvitationNotFound
			}
		}
		if !inv.StartsAt.After(h.now()) {
			return conflict("This session has already started")
		}

		var existing []CounsellingInvitationResponse
		if err := tx.Where("invitation_id = ? AND user_id = ?", id, uid).Limit(1).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) > 0 {
			if existing[0].State == state {
				return nil
			}
			if err := dropCalendarEvent(tx, existing[0].CalendarEventID, h.now()); err != nil {
				return err
			}
			if err := tx.Delete(&existing[0]).Error; err != nil {
				return err
			}
		}
		if state == "" {
			return nil
		}
		r := CounsellingInvitationResponse{InvitationID: id, UserID: uid, State: state}
		if state == "accepted" {
			var taken int64
			if err := tx.Model(&CounsellingInvitationResponse{}).Where("invitation_id = ? AND state = 'accepted'", id).Count(&taken).Error; err != nil {
				return err
			}
			if int(taken) >= inv.Seats {
				return conflict("All the seats for this session have been taken")
			}
			eventID, err := addCalendarEvent(tx, uid, inv.Title, inv.StartsAt, time.Duration(inv.DurationMin)*time.Minute, inv.Venue, inv.MeetingLink, h.now())
			if err != nil {
				return err
			}
			r.CalendarEventID = &eventID
		}
		return tx.Create(&r).Error
	})
	if err != nil {
		respondError(c, err)
		return
	}
	if state != "" {
		h.tell("institution", []uint{inv.InstitutionID}, notification.EventCounsellingInvitationResponse, map[string]any{"title": inv.Title, "state": state})
	}
	response.Success(c, http.StatusOK, "Response saved", gin.H{})
}

func (h *InvitationsHandler) accept(c *gin.Context)  { h.respond(c, "accepted") }
func (h *InvitationsHandler) decline(c *gin.Context) { h.respond(c, "declined") }
func (h *InvitationsHandler) undo(c *gin.Context)    { h.respond(c, "") }

func (h *InvitationsHandler) tell(kind string, ids []uint, event string, data map[string]any) {
	if h.notifier == nil || len(ids) == 0 {
		return
	}
	refs := make([]notification.Ref, len(ids))
	for i, id := range ids {
		refs[i] = notification.Ref{Type: kind, ID: id}
	}
	if err := h.notifier.Notify(context.Background(), notification.NotifyRequest{EventKey: event, Recipients: refs, Data: data}); err != nil {
		log.Printf("counselling: notification %s failed: %v", event, err)
	}
}
