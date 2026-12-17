package counselling

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
)

// nepalTime is Asia/Kathmandu as a fixed offset (no DST).
var nepalTime = time.FixedZone("Asia/Kathmandu", 5*3600+45*60)

var (
	sessionModes = map[string]bool{"online": true, "phone": true, "in_person": true}
	sessionSlots = map[string]bool{"10:00": true, "11:00": true, "12:00": true, "13:00": true, "14:00": true, "15:00": true, "16:00": true, "17:00": true}
)

const sessionLength = 45 * time.Minute

// apiError is an error with the status and message the client should see.
type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }

func badRequest(msg string) error { return &apiError{http.StatusBadRequest, msg} }
func conflict(msg string) error   { return &apiError{http.StatusConflict, msg} }

var errSessionNotFound = &apiError{http.StatusNotFound, "Session not found"}

func respondError(c *gin.Context, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		response.Error(c, ae.status, ae.message)
		return
	}
	log.Printf("counselling: request failed: %v", err)
	response.Error(c, http.StatusInternalServerError, "Something went wrong, please try again")
}

type SessionsHandler struct {
	db       *gorm.DB
	notifier notification.Notifier
	now      func() time.Time
}

func NewSessionsHandler(db *gorm.DB, notifier notification.Notifier) *SessionsHandler {
	return &SessionsHandler{db: db, notifier: notifier, now: time.Now}
}

func roleOf(c *gin.Context) string {
	return strings.ToLower(strings.TrimSpace(c.GetString("user_role")))
}

// requireStudent keeps institution and provider tokens out: their ids come
// from other tables and can equal a student's.
func requireStudent(c *gin.Context) {
	role, uid := roleOf(c), c.GetUint("user_id")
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

func requireStaff(c *gin.Context) {
	switch roleOf(c) {
	case "admin", "super_admin", "superadmin":
		c.Next()
	default:
		response.Error(c, http.StatusForbidden, "This is available to platform administrators only")
		c.Abort()
	}
}

func RegisterSessionRoutes(r *gin.Engine, authMW gin.HandlerFunc, h *SessionsHandler) {
	me := r.Group("/api/v1/me/counselling", authMW, requireStudent)
	me.GET("/sessions", h.list)
	me.POST("/sessions", h.create)
	me.PUT("/sessions/:id", h.reschedule)
	me.POST("/sessions/:id/cancel", h.cancel)
	me.POST("/sessions/:id/rating", h.rate)
	me.POST("/college-bookings/:id/cancel", h.cancelCollegeBooking)

	staff := r.Group("/api/v1/admin/counselling/bookings", authMW, requireStaff)
	staff.GET("", h.staffList)
	staff.POST("/:id/confirm", h.confirm)
	staff.POST("/:id/decline", h.decline)
	staff.POST("/:id/complete", h.complete)
}

type sessionRequest struct {
	Topic string `json:"topic"`
	Mode  string `json:"mode"`
	Date  string `json:"date"`
	Time  string `json:"time"`
	Notes string `json:"notes"`
	Phone string `json:"phone"`
}

func (h *SessionsHandler) validate(req *sessionRequest) error {
	req.Topic, req.Notes, req.Phone = strings.TrimSpace(req.Topic), strings.TrimSpace(req.Notes), strings.TrimSpace(req.Phone)
	if req.Topic == "" || utf8.RuneCountInString(req.Topic) > 120 {
		return badRequest("Choose what the session is about")
	}
	if !sessionModes[req.Mode] {
		return badRequest("Choose how you want to meet")
	}
	if req.Mode == "phone" && req.Phone == "" {
		return badRequest("Add the phone number we should call")
	}
	if utf8.RuneCountInString(req.Notes) > 600 || utf8.RuneCountInString(req.Phone) > 40 {
		return badRequest("That is longer than this form allows")
	}
	day, err := time.ParseInLocation("2006-01-02", req.Date, nepalTime)
	if err != nil {
		return badRequest("Choose a date")
	}
	today := h.now().In(nepalTime).Format("2006-01-02")
	if req.Date <= today {
		return badRequest("Choose a date from tomorrow onwards")
	}
	if day.Weekday() == time.Saturday {
		return badRequest("Sessions aren't available on Saturdays. Choose another day")
	}
	if !sessionSlots[req.Time] {
		return badRequest("Choose one of the available times")
	}
	return nil
}

// Session is one row of the student's counselling page, from either a
// platform booking or a booking on a college's public session.
type Session struct {
	ID            uint   `json:"id"`
	Source        string `json:"source"`
	Topic         string `json:"topic"`
	College       string `json:"college"`
	Mode          string `json:"mode"`
	Date          string `json:"date"`
	Time          string `json:"time"`
	Status        string `json:"status"`
	MeetingLink   string `json:"meeting_link"`
	Venue         string `json:"venue"`
	Notes         string `json:"notes"`
	Phone         string `json:"phone"`
	StaffNotes    string `json:"staff_notes"`
	DeclineReason string `json:"decline_reason"`
	Rating        int    `json:"rating"`
	Upcoming      bool   `json:"upcoming"`
	CanReschedule bool   `json:"can_reschedule"`
	CanCancel     bool   `json:"can_cancel"`
}

func isOpen(status string) bool {
	return status == "pending" || status == "confirmed" || status == "approved"
}

func toSession(b CounsellingBooking) Session {
	topic := b.Topic
	if topic == "" {
		topic = b.InterestedCourse
	}
	s := Session{
		ID: b.ID, Source: "platform", Topic: topic, College: b.College, Mode: b.SessionMode,
		Date: b.SessionDate, Time: b.SessionTime, Status: b.Status, Notes: b.StudentNotes, Phone: b.StudentPhone,
		StaffNotes: b.StaffNotes, DeclineReason: b.DeclineReason, Rating: b.Rating,
		Upcoming: isOpen(b.Status), CanReschedule: isOpen(b.Status), CanCancel: isOpen(b.Status),
	}
	if b.Status == "confirmed" {
		s.MeetingLink, s.Venue = b.MeetingLink, b.Venue
	}
	return s
}

func (h *SessionsHandler) list(c *gin.Context) {
	uid := c.GetUint("user_id")
	var bookings []CounsellingBooking
	if err := h.db.Where("user_id = ?", uid).Order("id DESC").Find(&bookings).Error; err != nil {
		respondError(c, err)
		return
	}
	out := []Session{}
	for _, b := range bookings {
		out = append(out, toSession(b))
	}

	var rows []struct {
		ID               uint
		Status           string
		Notes            *string
		SessionMode      *string
		MeetingLink      *string
		InterestedCourse *string
		Title            *string
		ScheduledAt      time.Time
		InstitutionName  *string
	}
	err := h.db.Raw(`
		SELECT b.id, b.status, b.notes, b.session_mode, b.meeting_link, b.interested_course,
		       s.title, s.scheduled_at, iu.institution_name
		  FROM institution_counselling_bookings b
		  JOIN institution_counselling_sessions s ON s.id = b.session_id
		  LEFT JOIN institution_users iu ON iu.id = s.institution_id
		 WHERE b.user_id = ? AND b.deleted_at IS NULL`, uid).Scan(&rows).Error
	if err != nil {
		respondError(c, err)
		return
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	for _, r := range rows {
		at := r.ScheduledAt.In(nepalTime)
		s := Session{
			ID: r.ID, Source: "college", Topic: str(r.Title), College: str(r.InstitutionName), Mode: str(r.SessionMode),
			Date: at.Format("2006-01-02"), Time: at.Format("15:04"), Status: r.Status, Notes: str(r.Notes),
			Upcoming: isOpen(r.Status), CanCancel: isOpen(r.Status),
		}
		if s.Topic == "" {
			s.Topic = str(r.InterestedCourse)
		}
		if r.Status == "confirmed" || r.Status == "approved" {
			s.MeetingLink = str(r.MeetingLink)
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date+out[i].Time < out[j].Date+out[j].Time })
	response.Success(c, http.StatusOK, "Sessions retrieved", gin.H{"sessions": out})
}

func (h *SessionsHandler) slotTaken(tx *gorm.DB, uid, except uint, date, at string) (bool, error) {
	var n int64
	err := tx.Model(&CounsellingBooking{}).
		Where("user_id = ? AND id <> ? AND session_date = ? AND session_time = ? AND status IN ?", uid, except, date, at, []string{"pending", "confirmed"}).
		Count(&n).Error
	return n > 0, err
}

func (h *SessionsHandler) create(c *gin.Context) {
	uid := c.GetUint("user_id")
	var req sessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, badRequest("Invalid request"))
		return
	}
	if err := h.validate(&req); err != nil {
		respondError(c, err)
		return
	}
	var user struct{ FirstName, LastName, Email string }
	if err := h.db.Raw(`SELECT first_name, last_name, email FROM users WHERE id = ? AND deleted_at IS NULL`, uid).Scan(&user).Error; err != nil {
		respondError(c, err)
		return
	}
	if user.Email == "" {
		respondError(c, &apiError{http.StatusNotFound, "Account not found"})
		return
	}
	taken, err := h.slotTaken(h.db, uid, 0, req.Date, req.Time)
	if err != nil {
		respondError(c, err)
		return
	}
	if taken {
		respondError(c, conflict("You already have a session at that date and time"))
		return
	}
	b := CounsellingBooking{
		UserID: uid, College: "StudSphere", ProgramLevel: "-", InterestedCourse: req.Topic, Topic: req.Topic,
		SessionMode: req.Mode, SessionDate: req.Date, SessionTime: req.Time,
		StudentName: strings.TrimSpace(user.FirstName + " " + user.LastName), StudentEmail: user.Email,
		StudentPhone: req.Phone, StudentNotes: req.Notes, Status: "pending",
	}
	if err := h.db.Create(&b).Error; err != nil {
		respondError(c, err)
		return
	}
	h.tellStaff(notification.EventCounsellingBookingCreated, map[string]any{"student_name": b.StudentName, "when": req.Date + " " + req.Time})
	response.Success(c, http.StatusCreated, "Session requested", toSession(b))
}

func pathID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		respondError(c, errSessionNotFound)
		return 0, false
	}
	return uint(id), true
}

// transition moves one booking from any of the `from` statuses, applying
// `changes` in the same conditional update, so two requests racing on the same
// booking cannot both succeed. ownerID 0 means a staff action.
func (h *SessionsHandler) transition(tx *gorm.DB, id, ownerID uint, from []string, changes map[string]any) (*CounsellingBooking, error) {
	scope := func() *gorm.DB {
		q := tx.Model(&CounsellingBooking{}).Where("id = ?", id)
		if ownerID != 0 {
			q = q.Where("user_id = ?", ownerID)
		}
		return q
	}
	var before CounsellingBooking
	if err := scope().First(&before).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errSessionNotFound
		}
		return nil, err
	}
	res := scope().Where("status IN ?", from).Updates(changes)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, conflict("This session has changed since you opened it. Refresh and try again")
	}
	return &before, nil
}

func dropCalendarEvent(tx *gorm.DB, id *uint, now time.Time) error {
	if id == nil {
		return nil
	}
	return tx.Exec(`UPDATE calendar_events SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`, now, *id).Error
}

// addCalendarEvent puts a session on the student's dashboard calendar.
func addCalendarEvent(tx *gorm.DB, userID uint, title string, start time.Time, length time.Duration, location, link string, now time.Time) (uint, error) {
	var id uint
	err := tx.Raw(`INSERT INTO calendar_events (created_at, updated_at, user_id, title, description, start_date, end_date, location, link, color, reminder, type)
		VALUES (?, ?, ?, ?, '', ?, ?, ?, ?, '', true, 'counselling') RETURNING id`,
		now, now, userID, title, start.UTC(), start.Add(length).UTC(), location, link).Scan(&id).Error
	return id, err
}

func (h *SessionsHandler) reschedule(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	uid := c.GetUint("user_id")
	var req sessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, badRequest("Invalid request"))
		return
	}
	if err := h.validate(&req); err != nil {
		respondError(c, err)
		return
	}
	err := h.db.Transaction(func(tx *gorm.DB) error {
		taken, err := h.slotTaken(tx, uid, id, req.Date, req.Time)
		if err != nil {
			return err
		}
		if taken {
			return conflict("You already have a session at that date and time")
		}
		before, err := h.transition(tx, id, uid, []string{"pending", "confirmed"}, map[string]any{
			"status": "pending", "topic": req.Topic, "interested_course": req.Topic, "session_mode": req.Mode,
			"session_date": req.Date, "session_time": req.Time, "student_notes": req.Notes, "student_phone": req.Phone,
			"meeting_link": "", "venue": "", "calendar_event_id": nil,
		})
		if err != nil {
			return err
		}
		return dropCalendarEvent(tx, before.CalendarEventID, h.now())
	})
	if err != nil {
		respondError(c, err)
		return
	}
	h.tellStaff(notification.EventCounsellingRequestChanged, map[string]any{"change": "rescheduled", "when": req.Date + " " + req.Time})
	response.Success(c, http.StatusOK, "Session moved", gin.H{})
}

func (h *SessionsHandler) cancel(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&req)
	reason := strings.TrimSpace(req.Reason)
	if utf8.RuneCountInString(reason) > 600 {
		respondError(c, badRequest("That is longer than this form allows"))
		return
	}
	var when string
	err := h.db.Transaction(func(tx *gorm.DB) error {
		before, err := h.transition(tx, id, c.GetUint("user_id"), []string{"pending", "confirmed"}, map[string]any{
			"status": "cancelled", "cancel_reason": reason, "calendar_event_id": nil,
		})
		if err != nil {
			return err
		}
		when = before.SessionDate + " " + before.SessionTime
		return dropCalendarEvent(tx, before.CalendarEventID, h.now())
	})
	if err != nil {
		respondError(c, err)
		return
	}
	h.tellStaff(notification.EventCounsellingRequestChanged, map[string]any{"change": "cancelled", "when": when})
	response.Success(c, http.StatusOK, "Session cancelled", gin.H{})
}

func (h *SessionsHandler) rate(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		Rating int `json:"rating"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, badRequest("Invalid request"))
		return
	}
	var owned int64
	if err := h.db.Model(&CounsellingBooking{}).Where("id = ? AND user_id = ?", id, c.GetUint("user_id")).Count(&owned).Error; err != nil {
		respondError(c, err)
		return
	}
	if owned == 0 {
		respondError(c, errSessionNotFound)
		return
	}
	if req.Rating < 1 || req.Rating > 5 {
		respondError(c, badRequest("Choose between 1 and 5 stars"))
		return
	}
	if _, err := h.transition(h.db, id, c.GetUint("user_id"), []string{"completed"}, map[string]any{"rating": req.Rating}); err != nil {
		respondError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Thanks for rating the session", gin.H{})
}

func (h *SessionsHandler) cancelCollegeBooking(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	uid := c.GetUint("user_id")
	err := h.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`UPDATE institution_counselling_bookings SET status = 'cancelled'
			WHERE id = ? AND user_id = ? AND deleted_at IS NULL AND status IN ('pending', 'confirmed', 'approved')`, id, uid)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var n int64
			if err := tx.Raw(`SELECT COUNT(*) FROM institution_counselling_bookings WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, id, uid).Scan(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				return errSessionNotFound
			}
			return conflict("This session can no longer be cancelled")
		}
		return tx.Exec(`UPDATE institution_counselling_sessions
			SET booked_seats = CASE WHEN booked_seats > 0 THEN booked_seats - 1 ELSE 0 END
			WHERE id = (SELECT session_id FROM institution_counselling_bookings WHERE id = ?)`, id).Error
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Session cancelled", gin.H{})
}

// validLink accepts only absolute http(s) URLs, since the link is rendered as
// an anchor in the student's browser.
func validLink(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

type staffBooking struct {
	CounsellingBooking
	Topic         string `json:"topic"`
	MeetingLink   string `json:"meeting_link"`
	Venue         string `json:"venue"`
	StaffNotes    string `json:"staff_notes"`
	CancelReason  string `json:"cancel_reason"`
	DeclineReason string `json:"decline_reason"`
	Rating        int    `json:"rating"`
}

func (h *SessionsHandler) staffList(c *gin.Context) {
	q := h.db.Order("id DESC").Limit(200)
	if status := c.Query("status"); status != "" {
		q = q.Where("status = ?", status)
	}
	var bookings []CounsellingBooking
	if err := q.Find(&bookings).Error; err != nil {
		respondError(c, err)
		return
	}
	out := []staffBooking{}
	for _, b := range bookings {
		out = append(out, staffBooking{b, b.Topic, b.MeetingLink, b.Venue, b.StaffNotes, b.CancelReason, b.DeclineReason, b.Rating})
	}
	response.Success(c, http.StatusOK, "Bookings retrieved", gin.H{"bookings": out})
}

func (h *SessionsHandler) confirm(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		MeetingLink string `json:"meeting_link"`
		Venue       string `json:"venue"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, badRequest("Invalid request"))
		return
	}
	req.MeetingLink, req.Venue = strings.TrimSpace(req.MeetingLink), strings.TrimSpace(req.Venue)
	if req.MeetingLink != "" && !validLink(req.MeetingLink) {
		respondError(c, badRequest("The meeting link must start with https://"))
		return
	}
	var studentID uint
	err := h.db.Transaction(func(tx *gorm.DB) error {
		before, err := h.transition(tx, id, 0, []string{"pending"}, map[string]any{"status": "confirmed", "meeting_link": req.MeetingLink, "venue": req.Venue})
		if err != nil {
			return err
		}
		switch {
		case before.SessionMode == "online" && req.MeetingLink == "":
			return badRequest("Add the meeting link for an online session")
		case before.SessionMode == "in_person" && req.Venue == "":
			return badRequest("Add the venue for an in-person session")
		}
		studentID = before.UserID
		start, err := time.ParseInLocation("2006-01-02 15:04", before.SessionDate+" "+before.SessionTime, nepalTime)
		if err != nil {
			return nil // a booking from before slots existed has a free-form time
		}
		topic := before.Topic
		if topic == "" {
			topic = before.InterestedCourse
		}
		eventID, err := addCalendarEvent(tx, before.UserID, "Counselling: "+topic, start, sessionLength, req.Venue, req.MeetingLink, h.now())
		if err != nil {
			return err
		}
		return tx.Model(&CounsellingBooking{}).Where("id = ?", id).Update("calendar_event_id", eventID).Error
	})
	if err != nil {
		respondError(c, err)
		return
	}
	h.tellStudent(studentID, notification.EventCounsellingBookingConfirmed, map[string]any{})
	response.Success(c, http.StatusOK, "Session confirmed", gin.H{})
}

func (h *SessionsHandler) decline(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&req)
	before, err := h.transition(h.db, id, 0, []string{"pending"}, map[string]any{"status": "declined", "decline_reason": strings.TrimSpace(req.Reason)})
	if err != nil {
		respondError(c, err)
		return
	}
	h.tellStudent(before.UserID, notification.EventCounsellingBookingDeclined, map[string]any{})
	response.Success(c, http.StatusOK, "Session declined", gin.H{})
}

func (h *SessionsHandler) complete(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		Notes string `json:"notes"`
	}
	_ = c.ShouldBindJSON(&req)
	before, err := h.transition(h.db, id, 0, []string{"confirmed"}, map[string]any{"status": "completed", "staff_notes": strings.TrimSpace(req.Notes)})
	if err != nil {
		respondError(c, err)
		return
	}
	h.tellStudent(before.UserID, notification.EventCounsellingBookingCompleted, map[string]any{})
	response.Success(c, http.StatusOK, "Session completed", gin.H{})
}

func (h *SessionsHandler) tellStudent(userID uint, event string, data map[string]any) {
	if h.notifier == nil || userID == 0 {
		return
	}
	if err := h.notifier.Notify(context.Background(), notification.NotifyRequest{
		EventKey: event, Recipients: []notification.Ref{{Type: "user", ID: userID}}, Data: data,
	}); err != nil {
		log.Printf("counselling: notification %s failed: %v", event, err)
	}
}

func (h *SessionsHandler) tellStaff(event string, data map[string]any) {
	if h.notifier == nil {
		return
	}
	audience, err := h.notifier.ForRoles(context.Background(), "superadmin")
	if err != nil || len(audience) == 0 {
		return
	}
	if err := h.notifier.Notify(context.Background(), notification.NotifyRequest{EventKey: event, Recipients: audience, Data: data}); err != nil {
		log.Printf("counselling: notification %s failed: %v", event, err)
	}
}
