// Package superadmincalendar is each superadmin's own calendar, separate from
// the student calendar.
package superadmincalendar

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
)

type Event struct {
	ID              uint           `gorm:"primarykey" json:"id"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
	UserID          uint           `gorm:"index;not null" json:"user_id"`
	Title           string         `gorm:"not null" json:"title"`
	Type            string         `gorm:"not null" json:"type"`
	Description     string         `gorm:"type:text" json:"description"`
	Location        string         `json:"location"`
	StartDate       time.Time      `json:"start_date"`
	EndDate         time.Time      `json:"end_date"`
	AllDay          bool           `gorm:"not null;default:false" json:"all_day"`
	Done            bool           `gorm:"not null;default:false" json:"done"`
	ReminderMinutes int            `gorm:"not null;default:0" json:"reminder_minutes"`
	RemindedAt      *time.Time     `json:"-"`
}

func (Event) TableName() string { return "superadmin_calendar_events" }

var (
	eventTypes = []string{"Exam", "Admission", "Review", "Ads", "Meeting", "Task"}
	// Allowed reminder choices (minutes before the start) and how they read.
	reminderLeads = map[int]string{0: "", 15: "15 minutes", 60: "1 hour", 1440: "1 day", 10080: "1 week"}
)

type eventRequest struct {
	Title           string     `json:"title"`
	Type            string     `json:"type"`
	Description     string     `json:"description"`
	Location        string     `json:"location"`
	StartDate       time.Time  `json:"start_date"`
	EndDate         *time.Time `json:"end_date"`
	AllDay          bool       `json:"all_day"`
	ReminderMinutes int        `json:"reminder_minutes"`
}

// apply validates the request and copies it onto e. The message is empty when
// the request is valid.
func (r eventRequest) apply(e *Event) string {
	title := strings.TrimSpace(r.Title)
	end := r.StartDate
	if r.EndDate != nil {
		end = *r.EndDate
	}
	_, knownReminder := reminderLeads[r.ReminderMinutes]
	switch {
	case title == "" || utf8.RuneCountInString(title) > 100:
		return "Give the event a title of up to 100 characters"
	case !slices.Contains(eventTypes, r.Type):
		return "Choose one of the event types"
	case utf8.RuneCountInString(r.Description) > 1000:
		return "Notes can be up to 1000 characters"
	case utf8.RuneCountInString(r.Location) > 300:
		return "That location or link is too long"
	case r.StartDate.Year() < 2000 || r.StartDate.Year() > 2100:
		return "Choose a valid start date"
	case !r.AllDay && !end.After(r.StartDate):
		return "The end time must be after the start time"
	case !knownReminder:
		return "Choose one of the reminder options"
	}
	// A new time or reminder means the old "already sent" no longer applies.
	if !e.StartDate.Equal(r.StartDate) || e.ReminderMinutes != r.ReminderMinutes {
		e.RemindedAt = nil
	}
	e.Title, e.Type, e.Description, e.Location = title, r.Type, r.Description, strings.TrimSpace(r.Location)
	e.StartDate, e.EndDate, e.AllDay, e.ReminderMinutes = r.StartDate.UTC(), end.UTC(), r.AllDay, r.ReminderMinutes
	return ""
}

type Handler struct {
	db       *gorm.DB
	notifier notification.Notifier
	now      func() time.Time
}

func NewHandler(db *gorm.DB, notifier notification.Notifier) *Handler {
	return &Handler{db: db, notifier: notifier, now: time.Now}
}

func (h *Handler) RegisterRoutes(r *gin.Engine, authMW, superadminMW gin.HandlerFunc) {
	g := r.Group("/api/v1/superadmin/calendar/events", authMW, superadminMW)
	g.GET("", h.list)
	g.POST("", h.create)
	g.PUT("/:id", h.update)
	g.PATCH("/:id/done", h.setDone)
	g.DELETE("/:id", h.remove)
}

func fail(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.Error(c, http.StatusNotFound, "Event not found")
		return
	}
	log.Printf("superadmin calendar: %v", err)
	response.Error(c, http.StatusInternalServerError, "Something went wrong")
}

// own loads the event named in the URL, only if it belongs to the caller.
func (h *Handler) own(c *gin.Context) (*Event, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid event ID")
		return nil, false
	}
	var e Event
	if err := h.db.Where("id = ? AND user_id = ?", id, c.GetUint("user_id")).First(&e).Error; err != nil {
		fail(c, err)
		return nil, false
	}
	return &e, true
}

func (h *Handler) list(c *gin.Context) {
	events := []Event{}
	// shortcut: newest 1000 without a date window; add from/to once someone nears that.
	if err := h.db.Where("user_id = ?", c.GetUint("user_id")).Order("start_date desc").Limit(1000).Find(&events).Error; err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Events retrieved", events)
}

// write validates the body onto e and saves it.
func (h *Handler) write(c *gin.Context, e *Event, status int) {
	var req eventRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request")
		return
	}
	if msg := req.apply(e); msg != "" {
		response.Error(c, http.StatusBadRequest, msg)
		return
	}
	if err := h.db.Save(e).Error; err != nil {
		fail(c, err)
		return
	}
	response.Success(c, status, "Event saved", e)
}

func (h *Handler) create(c *gin.Context) {
	h.write(c, &Event{UserID: c.GetUint("user_id")}, http.StatusCreated)
}

func (h *Handler) update(c *gin.Context) {
	if e, ok := h.own(c); ok {
		h.write(c, e, http.StatusOK)
	}
}

func (h *Handler) setDone(c *gin.Context) {
	e, ok := h.own(c)
	if !ok {
		return
	}
	var req struct {
		Done bool `json:"done"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.db.Model(e).Update("done", req.Done).Error; err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Event saved", e)
}

func (h *Handler) remove(c *gin.Context) {
	e, ok := h.own(c)
	if !ok {
		return
	}
	if err := h.db.Delete(e).Error; err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Event deleted", nil)
}

// SendDueReminders notifies owners of events whose reminder time has come. Each
// is claimed with a conditional update first, so it cannot be sent twice.
func (h *Handler) SendDueReminders() (int, error) {
	now := h.now().UTC()
	var due []Event
	if err := h.db.Where("reminder_minutes > 0 AND reminded_at IS NULL AND done = ? AND start_date > ?", false, now.Add(-24*time.Hour)).
		Order("start_date asc").Limit(500).Find(&due).Error; err != nil {
		return 0, err
	}
	sent := 0
	for _, e := range due {
		over := e.StartDate
		if e.AllDay {
			over = over.Add(24 * time.Hour)
		}
		if now.Before(e.StartDate.Add(-time.Duration(e.ReminderMinutes)*time.Minute)) || !now.Before(over) {
			continue
		}
		claim := h.db.Model(&Event{}).Where("id = ? AND reminded_at IS NULL", e.ID).Update("reminded_at", now)
		if claim.Error != nil || claim.RowsAffected != 1 {
			continue
		}
		if err := h.notifier.Notify(context.Background(), notification.NotifyRequest{
			EventKey:   notification.EventCalendarReminder,
			Recipients: []notification.Ref{{Type: "user", ID: e.UserID}},
			Data:       map[string]any{"title": e.Title, "in": reminderLeads[e.ReminderMinutes]},
			Link:       "/superadmin/dashboard",
		}); err != nil {
			log.Printf("superadmin calendar: reminder for event %d failed, will retry: %v", e.ID, err)
			h.db.Model(&Event{}).Where("id = ?", e.ID).Update("reminded_at", nil)
			continue
		}
		sent++
	}
	return sent, nil
}

// StartReminderWorker checks for due reminders every interval until stop is called.
func (h *Handler) StartReminderWorker(interval time.Duration) (stop func()) {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if _, err := h.SendDueReminders(); err != nil {
					log.Printf("superadmin calendar: reminder pass failed: %v", err)
				}
			}
		}
	}()
	return func() { close(done) }
}
