package invites

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func joinService(e *env, email string, err error) *Service {
	return NewService(e.db, Deps{
		OwnEmail: func(context.Context, uint) (string, error) { return email, err },
		Tokens:   NewTokens([]byte("test-secret")),
		Now:      func() time.Time { return e.now },
	})
}

func seedInvite(e *env, referrer uint, email, status string, expiresIn time.Duration) uint {
	e.t.Helper()
	inv := Invite{ReferrerUserID: referrer, EmailNormalized: email, MailboxKey: MailboxKey(email),
		Status: status, SendCount: 1, LastSentAt: e.now, CreatedAt: e.now, ExpiresAt: e.now.Add(expiresIn)}
	if err := e.db.Create(&inv).Error; err != nil {
		e.t.Fatal(err)
	}
	return inv.ID
}

func loadInvite(e *env, id uint) Invite {
	e.t.Helper()
	var inv Invite
	if err := e.db.First(&inv, id).Error; err != nil {
		e.t.Fatal(err)
	}
	return inv
}

func TestMarkJoinedFlipsTheMatchingInvite(t *testing.T) {
	for _, tc := range []struct{ name, invited, signedUp string }{
		{"same address", "friend@example.com", "friend@example.com"},
		{"case and space", "friend@example.com", " Friend@Example.com "},
		{"plus tag", "friend+uni@example.com", "friend@example.com"},
		{"gmail dots", "f.riend@gmail.com", "friend@googlemail.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			id := seedInvite(e, 1, tc.invited, StatusPending, time.Hour)
			other := seedInvite(e, 1, "someone-else@example.com", StatusPending, time.Hour)
			if err := joinService(e, tc.signedUp, nil).MarkJoined(context.Background(), 1, 50, 900); err != nil {
				t.Fatal(err)
			}
			got := loadInvite(e, id)
			if got.Status != StatusJoined || got.JoinedReferralID == nil || *got.JoinedReferralID != 900 ||
				got.JoinedAt == nil || !got.JoinedAt.Equal(e.now) {
				t.Fatalf("invite not flipped: %+v", got)
			}
			if got := loadInvite(e, other); got.Status != StatusPending {
				t.Fatalf("unrelated invite is %s", got.Status)
			}
		})
	}
}

func TestMarkJoinedLeavesOtherReferrersInvitePending(t *testing.T) {
	e := newEnv(t)
	theirs := seedInvite(e, 2, "friend@example.com", StatusPending, time.Hour)
	mine := seedInvite(e, 1, "friend@example.com", StatusPending, time.Hour)
	if err := joinService(e, "friend@example.com", nil).MarkJoined(context.Background(), 1, 50, 900); err != nil {
		t.Fatal(err)
	}
	if got := loadInvite(e, theirs); got.Status != StatusPending || got.JoinedReferralID != nil || got.JoinedAt != nil {
		t.Fatalf("other referrer's invite changed: %+v", got)
	}
	if got := loadInvite(e, mine); got.Status != StatusJoined {
		t.Fatalf("own invite is %s", got.Status)
	}
}

func TestMarkJoinedLeavesExpiredCancelledAndJoined(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		expiresIn    time.Duration
	}{
		{"expired", StatusPending, -time.Hour},
		{"expiring this instant", StatusPending, 0},
		{"cancelled", StatusCancelled, time.Hour},
		{"already joined", StatusJoined, time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			id := seedInvite(e, 1, "friend@example.com", tc.status, tc.expiresIn)
			if err := joinService(e, "friend@example.com", nil).MarkJoined(context.Background(), 1, 50, 900); err != nil {
				t.Fatal(err)
			}
			if got := loadInvite(e, id); got.Status != tc.status || got.JoinedReferralID != nil || got.JoinedAt != nil {
				t.Fatalf("invite changed: %+v", got)
			}
		})
	}
}

func TestMarkJoinedWithNothingToMatchIsNil(t *testing.T) {
	e := newEnv(t)
	for name, svc := range map[string]*Service{
		"no invite":       joinService(e, "friend@example.com", nil),
		"no such user":    joinService(e, "", gorm.ErrRecordNotFound),
		"unusable stored": joinService(e, "not an address", nil),
	} {
		if err := svc.MarkJoined(context.Background(), 1, 50, 900); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMarkJoinedFailuresAreReturnedAndLoggedWithoutTheAddress(t *testing.T) {
	e := newEnv(t)
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	err := joinService(e, "", errors.New("boom secret-friend@example.com")).MarkJoined(context.Background(), 1, 50, 900)
	if err == nil {
		t.Fatal("lookup failure was swallowed")
	}
	if !strings.Contains(buf.String(), "invites:") || strings.Contains(buf.String(), "secret-friend") {
		t.Fatalf("unexpected log output: %q", buf.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := joinService(e, "friend@example.com", nil).MarkJoined(ctx, 1, 50, 900); err == nil {
		t.Fatal("database failure was swallowed")
	}
}

func TestMarkJoinedWaitsForTheReferrerLock(t *testing.T) {
	e := newEnv(t)
	id := seedInvite(e, 1, "friend@example.com", StatusPending, time.Hour)
	tx := e.db.Begin()
	defer tx.Rollback()
	if err := lockReferrer(tx, 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := joinService(e, "friend@example.com", nil).MarkJoined(ctx, 1, 50, 900); err == nil {
		t.Fatal("MarkJoined ran while a cancel or send held the referrer's lock")
	}
	tx.Rollback()
	if got := loadInvite(e, id); got.Status != StatusPending {
		t.Fatalf("invite is %s", got.Status)
	}
}
