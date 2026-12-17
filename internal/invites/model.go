// Package invites holds student-sent email invites to join through the
// student's referral link.
package invites

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

const (
	StatusPending   = "pending"
	StatusJoined    = "joined"
	StatusCancelled = "cancelled"
)

const (
	MaxPerRequest  = 10
	MaxNoteRunes   = 200
	DailyLimit     = 20
	MonthlyLimit   = 100
	ResendCooldown = 24 * time.Hour
	MaxSends       = 3
	InviteTTL      = 30 * 24 * time.Hour
	TokenTTL       = 365 * 24 * time.Hour
)

// Invite is one address invited by one student. At most one non-cancelled row
// exists per (referrer, address); see EnsureSchema.
type Invite struct {
	ID              uint   `gorm:"primarykey"`
	ReferrerUserID  uint   `gorm:"index;not null"`
	EmailNormalized string `gorm:"size:254;not null"`
	// MailboxKey is MailboxKey(EmailNormalized): what dedupe and the caps key on.
	MailboxKey       string `gorm:"size:254;not null"`
	Note             string `gorm:"size:200"`
	Status           string `gorm:"size:16;not null;default:pending"`
	JoinedReferralID *uint
	JoinedAt         *time.Time
	SendCount        int `gorm:"not null;default:0"`
	LastSentAt       time.Time
	CreatedAt        time.Time
	ExpiresAt        time.Time `gorm:"not null"`
}

func (Invite) TableName() string { return "referral_invites" }

// InviteSend is the ledger of initial sends and resends that the daily and
// monthly limits count.
type InviteSend struct {
	ID             uint      `gorm:"primarykey"`
	InviteID       uint      `gorm:"index;not null"`
	ReferrerUserID uint      `gorm:"not null;index:idx_referral_invite_sends_referrer_sent,priority:1"`
	MailboxKey     string    `gorm:"size:254;not null;index:idx_referral_invite_sends_mailbox_sent,priority:1"`
	SentAt         time.Time `gorm:"not null;index:idx_referral_invite_sends_referrer_sent,priority:2;index:idx_referral_invite_sends_mailbox_sent,priority:2"`
	// Delivered is false for a resend that was recorded but not mailed
	// (suppressed address, or mailbox over its cap). Only delivered rows count
	// toward the per-mailbox cap.
	Delivered bool `gorm:"not null;default:false"`
}

func (InviteSend) TableName() string { return "referral_invite_sends" }

// Suppression is an address that opted out of all invite mail, kept only as a
// keyed hash.
type Suppression struct {
	ID        uint   `gorm:"primarykey"`
	EmailHash string `gorm:"size:64;not null;uniqueIndex"`
	CreatedAt time.Time
}

func (Suppression) TableName() string { return "invite_suppressions" }

// EnsureSchema creates or updates the invite tables and their indexes. It is
// idempotent.
func EnsureSchema(db *gorm.DB) error {
	if err := db.AutoMigrate(&Invite{}, &InviteSend{}, &Suppression{}); err != nil {
		return fmt.Errorf("migrate invite tables: %w", err)
	}
	// Partial, so a cancelled address can be invited again. Not expressible as
	// a struct tag without AutoMigrate trying to own it.
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS ux_referral_invites_referrer_mailbox
		ON referral_invites (referrer_user_id, mailbox_key)
		WHERE status <> 'cancelled'`).Error; err != nil {
		return fmt.Errorf("create referral_invites unique index: %w", err)
	}
	return nil
}
