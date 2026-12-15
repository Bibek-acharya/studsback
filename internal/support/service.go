package support

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"studsphere/backend/internal/notification"
)

var (
	ErrNotFound     = errors.New("ticket not found")
	ErrInvalidTopic = errors.New("invalid topic")
	ErrValidation   = errors.New("validation failed")
	ErrResolved     = errors.New("ticket is resolved")
	ErrRateLimited  = errors.New("too many tickets, try again later")
)

const (
	maxTicketsPerHour = 5
	codeBase          = 1040
	previewMax        = 140
)

type Service struct {
	repo     *Repository
	notifier notification.Notifier
}

func NewService(repo *Repository, notifier notification.Notifier) *Service {
	return &Service{repo: repo, notifier: notifier}
}

func validationErr(msg string) error { return fmt.Errorf("%w: %s", ErrValidation, msg) }

func validTopic(t string) bool {
	for _, k := range Topics {
		if k == t {
			return true
		}
	}
	return false
}

func preview(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= previewMax {
		return s
	}
	return string([]rune(s)[:previewMax])
}

func summary(t Ticket) TicketSummary {
	return TicketSummary{ID: t.ID, Code: t.Code, Topic: t.Topic, Subject: t.Subject, Status: t.Status,
		LastPreview: t.LastPreview, LastMessageAt: t.LastMessageAt}
}

func summaries(ts []Ticket) []TicketSummary {
	out := make([]TicketSummary, 0, len(ts))
	for _, t := range ts {
		out = append(out, summary(t))
	}
	return out
}

func (s *Service) detail(t *Ticket) (*TicketDetail, error) {
	msgs, err := s.repo.Messages(t.ID)
	if err != nil {
		return nil, err
	}
	d := &TicketDetail{TicketSummary: summary(*t), Messages: make([]MessageView, 0, len(msgs))}
	for _, m := range msgs {
		d.Messages = append(d.Messages, MessageView{ID: m.ID, AuthorType: m.AuthorType, Body: m.Body,
			HasAttachment: m.AttachmentKey != "", AttachmentName: m.AttachmentName, CreatedAt: m.CreatedAt})
	}
	return d, nil
}

func (s *Service) Create(ctx context.Context, userID uint, in CreateInput) (*TicketDetail, error) {
	_ = ctx
	if !validTopic(in.Topic) {
		return nil, ErrInvalidTopic
	}
	subject := strings.TrimSpace(in.Subject)
	if n := utf8.RuneCountInString(subject); n < 5 || n > 120 {
		return nil, validationErr("subject must be 5-120 characters")
	}
	body := strings.TrimSpace(in.Message)
	if n := utf8.RuneCountInString(body); n < 10 || n > 1000 {
		return nil, validationErr("message must be 10-1000 characters")
	}
	n, err := s.repo.CountCreatedSince(userID, time.Now().Add(-time.Hour))
	if err != nil {
		return nil, err
	}
	if n >= maxTicketsPerHour {
		return nil, ErrRateLimited
	}

	now := time.Now()
	t := &Ticket{UserID: userID, Topic: in.Topic, Subject: subject, Status: StatusOpen,
		LastPreview: preview(body), LastMessageAt: now}
	err = s.repo.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(t).Error; err != nil {
			return err
		}
		t.Code = fmt.Sprintf("SS-%d", codeBase+int(t.ID))
		if err := tx.Model(t).UpdateColumn("code", t.Code).Error; err != nil {
			return err
		}
		m := &Message{TicketID: t.ID, AuthorType: AuthorStudent, AuthorID: userID, Body: body}
		if in.Attachment != nil {
			m.AttachmentKey, m.AttachmentName = in.Attachment.Key, in.Attachment.Name
		}
		return tx.Create(m).Error
	})
	if err != nil {
		return nil, err
	}
	return s.detail(t)
}

func (s *Service) List(userID uint, status string) ([]TicketSummary, error) {
	ts, err := s.repo.List(userID, status)
	if err != nil {
		return nil, err
	}
	return summaries(ts), nil
}

// ListAll is the staff list across all users; each row carries the owner.
func (s *Service) ListAll(status string) ([]AdminTicketSummary, error) {
	ts, err := s.repo.List(0, status)
	if err != nil {
		return nil, err
	}
	out := make([]AdminTicketSummary, 0, len(ts))
	for _, t := range ts {
		out = append(out, AdminTicketSummary{TicketSummary: summary(t), UserID: t.UserID})
	}
	return out, nil
}

func mapFind(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

func (s *Service) Get(userID, ticketID uint) (*TicketDetail, error) {
	t, err := s.repo.FindForUser(userID, ticketID)
	if err != nil {
		return nil, mapFind(err)
	}
	return s.detail(t)
}

// GetAny is the staff read of any ticket's full thread, without an owner filter.
func (s *Service) GetAny(ticketID uint) (*AdminTicketDetail, error) {
	t, err := s.repo.FindByID(ticketID)
	if err != nil {
		return nil, mapFind(err)
	}
	d, err := s.detail(t)
	if err != nil {
		return nil, err
	}
	return &AdminTicketDetail{TicketDetail: *d, UserID: t.UserID}, nil
}

func validReply(body string) (string, error) {
	body = strings.TrimSpace(body)
	if n := utf8.RuneCountInString(body); n < 1 || n > 1000 {
		return "", validationErr("reply must be 1-1000 characters")
	}
	return body, nil
}

func (s *Service) addMessage(t *Ticket, authorType string, authorID uint, body, newStatus string) (*Message, error) {
	m := &Message{TicketID: t.ID, AuthorType: authorType, AuthorID: authorID, Body: body}
	now := time.Now()
	err := s.repo.db.Transaction(func(tx *gorm.DB) error {
		// Conditional write: a ticket resolved since it was read must not be reopened.
		res := tx.Model(&Ticket{}).Where("id = ? AND status <> ?", t.ID, StatusResolved).Updates(map[string]any{
			"status": newStatus, "last_preview": preview(body), "last_message_at": now,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrResolved
		}
		return tx.Create(m).Error
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (s *Service) Reply(ctx context.Context, userID, ticketID uint, body string) (*Message, error) {
	_ = ctx
	t, err := s.repo.FindForUser(userID, ticketID)
	if err != nil {
		return nil, mapFind(err)
	}
	if t.Status == StatusResolved {
		return nil, ErrResolved
	}
	body, err = validReply(body)
	if err != nil {
		return nil, err
	}
	return s.addMessage(t, AuthorStudent, userID, body, StatusOpen)
}

// StaffReply adds a staff message and marks the ticket awaiting the student.
func (s *Service) StaffReply(ctx context.Context, staffID, ticketID uint, body string) (*Message, error) {
	t, err := s.repo.FindByID(ticketID)
	if err != nil {
		return nil, mapFind(err)
	}
	if t.Status == StatusResolved {
		return nil, ErrResolved
	}
	body, err = validReply(body)
	if err != nil {
		return nil, err
	}
	m, err := s.addMessage(t, AuthorStaff, staffID, body, StatusAwaitingStudent)
	if err != nil {
		return nil, err
	}
	s.notify(ctx, notification.EventSupportTicketReply, t)
	return m, nil
}

// notify sends a student-facing event; failures are logged, never returned.
func (s *Service) notify(ctx context.Context, event string, t *Ticket) {
	if s.notifier == nil {
		return
	}
	err := s.notifier.Notify(ctx, notification.NotifyRequest{
		EventKey:   event,
		Recipients: []notification.Ref{{Type: "user", ID: t.UserID}},
		Data:       map[string]any{"code": t.Code, "subject": t.Subject},
	})
	if err != nil {
		log.Printf("support: notify %s for ticket %d: %v", event, t.ID, err)
	}
}

func (s *Service) SetStatus(ctx context.Context, ticketID uint, status string) error {
	switch status {
	case StatusOpen, StatusAwaitingStudent, StatusResolved:
	default:
		return validationErr("invalid status")
	}
	t, err := s.repo.FindByID(ticketID)
	if err != nil {
		return mapFind(err)
	}
	upd := map[string]any{"status": status, "resolved_at": nil}
	if status == StatusResolved {
		upd["resolved_at"] = time.Now()
	}
	if err := s.repo.db.Model(&Ticket{}).Where("id = ?", t.ID).Updates(upd).Error; err != nil {
		return err
	}
	if status == StatusResolved && t.Status != StatusResolved {
		s.notify(ctx, notification.EventSupportTicketResolved, t)
	}
	return nil
}

// AttachmentFor returns the storage key and display name of a message
// attachment, scoped to the ticket owner. Anything else is ErrNotFound.
func (s *Service) AttachmentFor(userID, ticketID, messageID uint) (key, name string, err error) {
	t, err := s.repo.FindForUser(userID, ticketID)
	if err != nil {
		return "", "", mapFind(err)
	}
	return s.attachmentOf(t, messageID)
}

// AttachmentForAny is the staff variant of AttachmentFor: no owner filter.
func (s *Service) AttachmentForAny(ticketID, messageID uint) (key, name string, err error) {
	t, err := s.repo.FindByID(ticketID)
	if err != nil {
		return "", "", mapFind(err)
	}
	return s.attachmentOf(t, messageID)
}

func (s *Service) attachmentOf(t *Ticket, messageID uint) (key, name string, err error) {
	var m Message
	if err := s.repo.db.Where("id = ? AND ticket_id = ?", messageID, t.ID).First(&m).Error; err != nil {
		return "", "", mapFind(err)
	}
	if m.AttachmentKey == "" {
		return "", "", ErrNotFound
	}
	return m.AttachmentKey, m.AttachmentName, nil
}
