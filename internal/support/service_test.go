package support

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"studsphere/backend/internal/notification"
)

type captureNotifier struct {
	Last     *notification.NotifyRequest
	Calls    []notification.NotifyRequest
	Roles    [][]string
	Audience []notification.Ref
}

func (c *captureNotifier) Notify(_ context.Context, req notification.NotifyRequest) error {
	c.Last = &req
	c.Calls = append(c.Calls, req)
	return nil
}

func (c *captureNotifier) NotifyTx(ctx context.Context, _ *gorm.DB, req notification.NotifyRequest) error {
	return c.Notify(ctx, req)
}

func (c *captureNotifier) ForRoles(_ context.Context, roles ...string) ([]notification.Ref, error) {
	c.Roles = append(c.Roles, roles)
	return c.Audience, nil
}

func newTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&Ticket{}, &Message{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewService(NewRepository(db), &captureNotifier{}), db
}

func mk(t *testing.T, s *Service, uid uint) *TicketDetail {
	t.Helper()
	d, err := s.Create(context.Background(), uid, CreateInput{Topic: "account", Subject: "Cannot log in", Message: "I cannot log in to my account"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return d
}

func TestCreateSetsCodeAndFirstMessage(t *testing.T) {
	s, _ := newTestService(t)
	d := mk(t, s, 1)
	if d.ID != 1 || d.Code != "SS-1041" || d.Status != StatusOpen {
		t.Fatalf("unexpected ticket: %+v", d)
	}
	if len(d.Messages) != 1 || d.Messages[0].AuthorType != "student" {
		t.Fatalf("messages: %+v", d.Messages)
	}
	if d.LastPreview != "I cannot log in to my account" {
		t.Fatalf("preview: %q", d.LastPreview)
	}
}

func TestCreateRejectsBadTopicAndShortFields(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	if _, err := s.Create(ctx, 1, CreateInput{Topic: "nope", Subject: "Valid subject", Message: "Valid message body"}); !errors.Is(err, ErrInvalidTopic) {
		t.Fatalf("topic: %v", err)
	}
	if _, err := s.Create(ctx, 1, CreateInput{Topic: "coins", Subject: "abcd", Message: "Valid message body"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("subject: %v", err)
	}
	if _, err := s.Create(ctx, 1, CreateInput{Topic: "coins", Subject: "Valid subject", Message: "123456789"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("message: %v", err)
	}
	if _, err := s.Create(ctx, 1, CreateInput{Topic: "coins", Subject: "Valid subject", Message: strings.Repeat("x", 1001)}); !errors.Is(err, ErrValidation) {
		t.Fatalf("long message: %v", err)
	}
}

func TestCreateRateLimitsSixthTicketInHour(t *testing.T) {
	s, _ := newTestService(t)
	for i := 0; i < 5; i++ {
		mk(t, s, 1)
	}
	_, err := s.Create(context.Background(), 1, CreateInput{Topic: "account", Subject: "Cannot log in", Message: "I cannot log in to my account"})
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("want ErrRateLimited, got %v", err)
	}
	mk(t, s, 2) // other users unaffected
}

func TestListFiltersOpenAndResolvedAndIsolatesUsers(t *testing.T) {
	s, _ := newTestService(t)
	a, b, c := mk(t, s, 1), mk(t, s, 1), mk(t, s, 1)
	mk(t, s, 2)
	ctx := context.Background()
	if err := s.SetStatus(ctx, a.ID, StatusResolved); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StaffReply(ctx, 99, b.ID, "We are looking"); err != nil {
		t.Fatal(err)
	}
	open, _ := s.List(1, "open")
	if len(open) != 2 {
		t.Fatalf("open: %+v", open)
	}
	res, _ := s.List(1, "resolved")
	if len(res) != 1 || res[0].ID != a.ID {
		t.Fatalf("resolved: %+v", res)
	}
	all, _ := s.List(1, "")
	if len(all) != 3 {
		t.Fatalf("all: %d", len(all))
	}
	for _, x := range all {
		if x.ID == 4 {
			t.Fatal("leaked user 2 ticket")
		}
	}
	_ = c
	other, _ := s.List(2, "")
	if len(other) != 1 {
		t.Fatalf("user2: %+v", other)
	}
}

func TestGetOtherUsersTicketIsNotFound(t *testing.T) {
	s, _ := newTestService(t)
	d := mk(t, s, 1)
	if _, err := s.Get(2, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
	if _, err := s.Reply(context.Background(), 2, d.ID, "hello"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reply: %v", err)
	}
}

func TestReplyOnResolvedReturnsErrResolved(t *testing.T) {
	s, db := newTestService(t)
	d := mk(t, s, 1)
	ctx := context.Background()
	if err := s.SetStatus(ctx, d.ID, StatusResolved); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reply(ctx, 1, d.ID, "more info"); !errors.Is(err, ErrResolved) {
		t.Fatalf("got %v", err)
	}
	var n int64
	db.Model(&Message{}).Where("ticket_id = ?", d.ID).Count(&n)
	if n != 1 {
		t.Fatalf("messages = %d, want 1", n)
	}
}

func TestStudentReplyReopensAwaitingToOpen(t *testing.T) {
	s, _ := newTestService(t)
	d := mk(t, s, 1)
	ctx := context.Background()
	if _, err := s.StaffReply(ctx, 99, d.ID, "Please send a screenshot"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(1, d.ID)
	if got.Status != StatusAwaitingStudent {
		t.Fatalf("status %s", got.Status)
	}
	if _, err := s.Reply(ctx, 1, d.ID, "Here it is"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(1, d.ID)
	if got.Status != StatusOpen || len(got.Messages) != 3 || got.LastPreview != "Here it is" {
		t.Fatalf("got %+v", got)
	}
}

func TestAttachmentForOwnerScoped(t *testing.T) {
	s, db := newTestService(t)
	d, err := s.Create(context.Background(), 1, CreateInput{Topic: "account", Subject: "Cannot log in",
		Message: "I cannot log in to my account", Attachment: &Attachment{Key: "support/1/x-a.png", Name: "a.png"}})
	if err != nil {
		t.Fatal(err)
	}
	mid := d.Messages[0].ID
	key, name, err := s.AttachmentFor(1, d.ID, mid)
	if err != nil || key != "support/1/x-a.png" || name != "a.png" {
		t.Fatalf("owner: %q %q %v", key, name, err)
	}
	if _, _, err := s.AttachmentFor(2, d.ID, mid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-owner: %v", err)
	}
	if _, _, err := s.AttachmentFor(1, d.ID, mid+99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing msg: %v", err)
	}
	m2, err := s.Reply(context.Background(), 1, d.ID, "follow up")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AttachmentFor(1, d.ID, m2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no attachment: %v", err)
	}
	_ = db
}

func TestStaffSetStatusOpenReopensResolvedTicket(t *testing.T) {
	s, _ := newTestService(t)
	d := mk(t, s, 1)
	ctx := context.Background()
	if err := s.SetStatus(ctx, d.ID, StatusResolved); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(ctx, d.ID, StatusOpen); err != nil {
		t.Fatal(err)
	}
	var tk Ticket
	if err := s.repo.db.First(&tk, d.ID).Error; err != nil {
		t.Fatal(err)
	}
	if tk.Status != StatusOpen || tk.ResolvedAt != nil {
		t.Fatalf("status %q resolved_at %v", tk.Status, tk.ResolvedAt)
	}
	if _, err := s.Reply(ctx, 1, d.ID, "thanks, one more thing"); err != nil {
		t.Fatalf("reply after reopen: %v", err)
	}
}
