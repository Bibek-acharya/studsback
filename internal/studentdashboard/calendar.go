package studentdashboard

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
)

// The calendar's six categories. Older rows carry lowercase or free-form types,
// so every read and write goes through NormalizeEventType.
var eventTypes = []string{"Admission", "Entrance", "Counselling", "Scholarship", "Event", "Task"}

func NormalizeEventType(t string) string {
	t = strings.TrimSpace(t)
	for _, known := range eventTypes {
		if strings.EqualFold(t, known) {
			return known
		}
	}
	return "Event"
}

// reminderLeads maps the allowed reminder choices (minutes before the start)
// to how they read in the notification.
var reminderLeads = map[int]string{0: "", 15: "15 minutes", 60: "1 hour", 1440: "1 day", 10080: "1 week"}

const (
	maxTitle     = 100
	maxNotes     = 1000
	maxLocation  = 300
	defaultSpan  = time.Hour
	listCap      = 1000
	minEventYear = 2000
	maxEventYear = 2100
)

type calendarError struct{ message string }

func (e *calendarError) Error() string { return e.message }

func invalid(msg string) error { return &calendarError{msg} }

func parseEventTime(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func validLink(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// check validates an event as it would be stored.
func (e *CalendarEvent) check() error {
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" || utf8.RuneCountInString(e.Title) > maxTitle {
		return invalid("Give the event a title of up to 100 characters")
	}
	if utf8.RuneCountInString(e.Description) > maxNotes {
		return invalid("Notes can be up to 1000 characters")
	}
	if utf8.RuneCountInString(e.Location) > maxLocation || utf8.RuneCountInString(e.Link) > 1000 {
		return invalid("That location or link is too long")
	}
	if !validLink(e.Link) {
		return invalid("A link must start with https://")
	}
	if e.StartDate.IsZero() || e.StartDate.Year() < minEventYear || e.StartDate.Year() > maxEventYear {
		return invalid("Choose a valid start date")
	}
	if !e.AllDay && !e.EndDate.After(e.StartDate) {
		return invalid("The end time must be after the start time")
	}
	if _, ok := reminderLeads[e.ReminderMinutes]; !ok {
		return invalid("Choose one of the reminder options")
	}
	return nil
}

func (s *Service) CreateCalendarEvent(userID uint, req CalendarEventRequest) (*CalendarEvent, error) {
	start, ok := parseEventTime(req.StartDate)
	if !ok {
		return nil, invalid("Choose a valid start date")
	}
	end, hasEnd := parseEventTime(req.EndDate)
	if !hasEnd {
		end = start
		if !req.AllDay {
			end = start.Add(defaultSpan)
		}
	}
	minutes := 0
	switch {
	case req.ReminderMinutes != nil:
		minutes = *req.ReminderMinutes
	case req.Reminder:
		minutes = 60 // the old yes/no flag
	}
	event := &CalendarEvent{
		UserID: userID, Title: req.Title, Description: req.Description, StartDate: start, EndDate: end,
		Location: strings.TrimSpace(req.Location), Link: strings.TrimSpace(req.Link), Color: req.Color,
		Type: NormalizeEventType(req.Type), AllDay: req.AllDay, ReminderMinutes: minutes, Reminder: minutes > 0,
	}
	if err := event.check(); err != nil {
		return nil, err
	}
	return event, s.repo.CreateCalendarEvent(event)
}

func (s *Service) UpdateCalendarEvent(eventID, userID uint, req CalendarEventUpdateRequest) (*CalendarEvent, error) {
	event, err := s.repo.GetCalendarEventByID(eventID, userID)
	if err != nil {
		return nil, err
	}
	before := *event

	if req.Title != nil {
		event.Title = *req.Title
	}
	if req.Description != nil {
		event.Description = *req.Description
	}
	if req.Location != nil {
		event.Location = strings.TrimSpace(*req.Location)
	}
	if req.Link != nil {
		event.Link = strings.TrimSpace(*req.Link)
	}
	if req.Color != nil {
		event.Color = *req.Color
	}
	if req.Type != nil {
		event.Type = NormalizeEventType(*req.Type)
	}
	if req.AllDay != nil {
		event.AllDay = *req.AllDay
	}
	if req.Done != nil {
		event.Done = *req.Done
	}
	if req.StartDate != nil {
		t, ok := parseEventTime(*req.StartDate)
		if !ok {
			return nil, invalid("Choose a valid start date")
		}
		event.StartDate = t
	}
	if req.EndDate != nil {
		if t, ok := parseEventTime(*req.EndDate); ok {
			event.EndDate = t
		} else if strings.TrimSpace(*req.EndDate) == "" && event.AllDay {
			event.EndDate = event.StartDate
		} else {
			return nil, invalid("The end time must be after the start time")
		}
	}
	if req.ReminderMinutes != nil {
		event.ReminderMinutes = *req.ReminderMinutes
		event.Reminder = event.ReminderMinutes > 0
	} else if req.Reminder != nil {
		event.Reminder = *req.Reminder
		if *req.Reminder && event.ReminderMinutes == 0 {
			event.ReminderMinutes = 60
		} else if !*req.Reminder {
			event.ReminderMinutes = 0
		}
	}
	if err := event.check(); err != nil {
		return nil, err
	}
	// A new time or a new reminder means the old "already sent" no longer applies.
	if !event.StartDate.Equal(before.StartDate) || event.AllDay != before.AllDay || event.ReminderMinutes != before.ReminderMinutes {
		event.RemindedAt = nil
	}
	if err := s.repo.SaveCalendarEvent(event); err != nil {
		return nil, err
	}
	return event, nil
}

func (s *Service) GetCalendarEvents(userID uint, from, to time.Time) ([]CalendarEvent, error) {
	return s.repo.ListCalendarEvents(userID, from, to, listCap)
}

func (s *Service) GetCalendarEventByID(eventID, userID uint) (*CalendarEvent, error) {
	return s.repo.GetCalendarEventByID(eventID, userID)
}

func (s *Service) DeleteCalendarEvent(eventID, userID uint) error {
	return s.repo.DeleteCalendarEvent(eventID, userID)
}

// SendDueReminders tells students about events whose reminder time has come.
// It returns how many it sent. Each reminder is claimed with a conditional
// update before it is sent, so two passes (or two servers) cannot both send it.
func (s *Service) SendDueReminders() (int, error) {
	now := s.now()
	candidates, err := s.repo.RemindersNotYetSent(now.Add(-24 * time.Hour))
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, e := range candidates {
		remindAt := e.StartDate.Add(-time.Duration(e.ReminderMinutes) * time.Minute)
		over := e.StartDate
		if e.AllDay {
			over = e.StartDate.Add(24 * time.Hour)
		}
		if now.Before(remindAt) || !now.Before(over) {
			continue
		}
		claimed, err := s.repo.ClaimReminder(e.ID, now)
		if err != nil || !claimed {
			continue
		}
		if s.notifier == nil {
			continue
		}
		if err := s.notifier.Notify(context.Background(), notification.NotifyRequest{
			EventKey:   notification.EventCalendarReminder,
			Recipients: []notification.Ref{{Type: "user", ID: e.UserID}},
			Data:       map[string]any{"title": e.Title, "in": reminderLeads[e.ReminderMinutes]},
		}); err != nil {
			log.Printf("calendar: reminder for event %d failed, will retry: %v", e.ID, err)
			_ = s.repo.ReleaseReminder(e.ID)
			continue
		}
		sent++
	}
	return sent, nil
}

// StartReminderWorker checks for due reminders every interval until stop is called.
func (s *Service) StartReminderWorker(interval time.Duration) (stop func()) {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if _, err := s.SendDueReminders(); err != nil {
					log.Printf("calendar: reminder pass failed: %v", err)
				}
			}
		}
	}()
	return func() { close(done) }
}

// ---- HTTP

func calendarFail(c *gin.Context, err error, fallback string) {
	var ce *calendarError
	switch {
	case errors.As(err, &ce):
		response.Error(c, http.StatusBadRequest, ce.message)
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.Error(c, http.StatusNotFound, "Event not found")
	default:
		log.Printf("calendar: %s: %v", fallback, err)
		response.Error(c, http.StatusInternalServerError, fallback)
	}
}

func toCalendarEventResponse(e *CalendarEvent) CalendarEventResponse {
	return CalendarEventResponse{
		ID: e.ID, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, UserID: e.UserID, Title: e.Title,
		Description: e.Description, StartDate: e.StartDate, EndDate: e.EndDate, Location: e.Location,
		Link: e.Link, Color: e.Color, Reminder: e.ReminderMinutes > 0, ReminderMinutes: e.ReminderMinutes,
		Type: NormalizeEventType(e.Type), AllDay: e.AllDay, Done: e.Done,
	}
}

func eventID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(c, http.StatusBadRequest, "Invalid event ID")
		return 0, false
	}
	return uint(id), true
}

func (h *Handler) GetCalendarEvents(c *gin.Context) {
	now := h.service.now()
	from, to := now.AddDate(-1, 0, 0), now.AddDate(2, 0, 0)
	if v := c.Query("from"); v != "" {
		t, ok := parseEventTime(v)
		if !ok {
			response.Error(c, http.StatusBadRequest, "from must be a date")
			return
		}
		from = t
	}
	if v := c.Query("to"); v != "" {
		t, ok := parseEventTime(v)
		if !ok {
			response.Error(c, http.StatusBadRequest, "to must be a date")
			return
		}
		to = t
	}
	events, err := h.service.GetCalendarEvents(c.GetUint("user_id"), from, to)
	if err != nil {
		calendarFail(c, err, "Failed to retrieve calendar events")
		return
	}
	out := make([]CalendarEventResponse, len(events))
	for i := range events {
		out[i] = toCalendarEventResponse(&events[i])
	}
	response.Success(c, http.StatusOK, "Calendar events retrieved successfully", out)
}

func (h *Handler) GetCalendarEventByID(c *gin.Context) {
	id, ok := eventID(c)
	if !ok {
		return
	}
	event, err := h.service.GetCalendarEventByID(id, c.GetUint("user_id"))
	if err != nil {
		calendarFail(c, err, "Failed to retrieve the event")
		return
	}
	response.Success(c, http.StatusOK, "Event retrieved successfully", toCalendarEventResponse(event))
}

func (h *Handler) CreateCalendarEvent(c *gin.Context) {
	var req CalendarEventRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request")
		return
	}
	event, err := h.service.CreateCalendarEvent(c.GetUint("user_id"), req)
	if err != nil {
		calendarFail(c, err, "Failed to create event")
		return
	}
	response.Success(c, http.StatusCreated, "Event created successfully", toCalendarEventResponse(event))
}

func (h *Handler) UpdateCalendarEvent(c *gin.Context) {
	id, ok := eventID(c)
	if !ok {
		return
	}
	var req CalendarEventUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request")
		return
	}
	event, err := h.service.UpdateCalendarEvent(id, c.GetUint("user_id"), req)
	if err != nil {
		calendarFail(c, err, "Failed to update event")
		return
	}
	response.Success(c, http.StatusOK, "Event updated successfully", toCalendarEventResponse(event))
}

func (h *Handler) DeleteCalendarEvent(c *gin.Context) {
	id, ok := eventID(c)
	if !ok {
		return
	}
	if err := h.service.DeleteCalendarEvent(id, c.GetUint("user_id")); err != nil {
		calendarFail(c, err, "Failed to delete event")
		return
	}
	response.Success(c, http.StatusOK, "Event deleted successfully", nil)
}
