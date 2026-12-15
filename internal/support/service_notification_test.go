package support

import (
	"context"
	"errors"
	"testing"

	"studsphere/backend/internal/notification"
)

func assertTemplates(t *testing.T, req notification.NotifyRequest) {
	t.Helper()
	def, ok := notification.Registry[req.EventKey]
	if !ok {
		t.Fatalf("unknown event key %q", req.EventKey)
	}
	if _, err := notification.ResolveTemplate(def.TitleTpl, req.Data); err != nil {
		t.Errorf("title template for %s: %v", req.EventKey, err)
	}
	if _, err := notification.ResolveTemplate(def.BodyTpl, req.Data); err != nil {
		t.Errorf("body template for %s: %v", req.EventKey, err)
	}
}

func notifierOf(s *Service) *captureNotifier { return s.notifier.(*captureNotifier) }

func TestStaffReplyNotifiesStudentAndSetsAwaitingStudent(t *testing.T) {
	s, _ := newTestService(t)
	d := mk(t, s, 7)
	if _, err := s.StaffReply(context.Background(), 99, d.ID, "Please send a screenshot"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(7, d.ID)
	if got.Status != StatusAwaitingStudent {
		t.Fatalf("status = %s", got.Status)
	}
	n := notifierOf(s).Last
	if n == nil || n.EventKey != notification.EventSupportTicketReply {
		t.Fatalf("got %+v", n)
	}
	if len(n.Recipients) != 1 || n.Recipients[0] != (notification.Ref{Type: "user", ID: 7}) {
		t.Fatalf("recipients %+v", n.Recipients)
	}
	if n.Data["code"] != d.Code || n.Data["subject"] != d.Subject {
		t.Fatalf("data %+v", n.Data)
	}
	assertTemplates(t, *n)
}

func TestSetStatusResolvedNotifiesAndStampsResolvedAt(t *testing.T) {
	s, db := newTestService(t)
	d := mk(t, s, 7)
	if err := s.SetStatus(context.Background(), d.ID, StatusResolved); err != nil {
		t.Fatal(err)
	}
	var tk Ticket
	db.First(&tk, d.ID)
	if tk.Status != StatusResolved || tk.ResolvedAt == nil {
		t.Fatalf("ticket %+v", tk)
	}
	n := notifierOf(s).Last
	if n == nil || n.EventKey != notification.EventSupportTicketResolved {
		t.Fatalf("got %+v", n)
	}
	if n.Recipients[0] != (notification.Ref{Type: "user", ID: 7}) || n.Data["code"] != d.Code || n.Data["subject"] != d.Subject {
		t.Fatalf("req %+v", n)
	}
	assertTemplates(t, *n)
	// resolving again does not notify twice
	_ = s.SetStatus(context.Background(), d.ID, StatusResolved)
	if len(notifierOf(s).Calls) != 1 {
		t.Fatalf("calls = %d", len(notifierOf(s).Calls))
	}
}

func TestStaffReplyOnResolvedReturnsErrResolved(t *testing.T) {
	s, db := newTestService(t)
	d := mk(t, s, 7)
	ctx := context.Background()
	_ = s.SetStatus(ctx, d.ID, StatusResolved)
	if _, err := s.StaffReply(ctx, 99, d.ID, "hello"); !errors.Is(err, ErrResolved) {
		t.Fatalf("got %v", err)
	}
	var n int64
	db.Model(&Message{}).Where("ticket_id = ?", d.ID).Count(&n)
	if n != 1 {
		t.Fatalf("messages = %d", n)
	}
}

// Simulates a ticket resolved between the read and the write.
func TestAddMessageOnStaleResolvedTicketIsRejected(t *testing.T) {
	s, db := newTestService(t)
	d := mk(t, s, 7)
	stale, _ := s.repo.FindByID(d.ID) // read while still open
	_ = s.SetStatus(context.Background(), d.ID, StatusResolved)
	if _, err := s.addMessage(stale, AuthorStaff, 99, "late", StatusAwaitingStudent); !errors.Is(err, ErrResolved) {
		t.Fatalf("got %v", err)
	}
	var tk Ticket
	db.First(&tk, d.ID)
	if tk.Status != StatusResolved {
		t.Fatalf("reopened: %s", tk.Status)
	}
	var n int64
	db.Model(&Message{}).Where("ticket_id = ?", d.ID).Count(&n)
	if n != 1 {
		t.Fatalf("messages = %d", n)
	}
}

func TestSetStatusRejectsUnknownStatus(t *testing.T) {
	s, _ := newTestService(t)
	d := mk(t, s, 7)
	if err := s.SetStatus(context.Background(), d.ID, "bogus"); !errors.Is(err, ErrValidation) {
		t.Fatalf("got %v", err)
	}
}
