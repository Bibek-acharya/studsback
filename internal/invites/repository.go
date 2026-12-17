package invites

import (
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"gorm.io/gorm"
)

// lockReferrer serialises everything that reads or changes one student's quota
// or invites until tx ends. Without it two requests can both see 19 of 20.
func lockReferrer(tx *gorm.DB, referrerID uint) error {
	h := fnv.New64a()
	fmt.Fprintf(h, "studsphere/invites/referrer/%d", referrerID)
	return tx.Exec(`SELECT pg_advisory_xact_lock(?)`, int64(h.Sum64())).Error
}

// lockMailbox serialises the per-mailbox cap across students. Always taken
// after lockReferrer. The two-key form is a separate lock space, so it cannot
// collide with a referrer lock and invert that order.
func lockMailbox(tx *gorm.DB, mailboxKey string) error {
	h := fnv.New32a()
	h.Write([]byte(mailboxKey))
	return tx.Exec(`SELECT pg_advisory_xact_lock(?, ?)`, mailboxLockClass, int32(h.Sum32())).Error
}

const mailboxLockClass int32 = 0x696e7674 // "invt"

const (
	// mailboxWindow is the rolling window of both per-mailbox caps.
	mailboxWindow = 30 * 24 * time.Hour
	// MaxPerMailbox is how many invite emails one mailbox receives per window,
	// from all students together.
	MaxPerMailbox = 5
)

// sendHistory is what one student has already sent to one mailbox, over all
// their invite rows including cancelled ones.
type sendHistory struct {
	count int       // sends inside mailboxWindow
	last  time.Time // most recent of them, zero if none
}

func (h sendHistory) coolingDown(now time.Time) bool {
	return !h.last.IsZero() && now.Sub(h.last) < ResendCooldown
}

// historyFor returns the referrer's history per mailbox key, for the given keys.
func historyFor(tx *gorm.DB, referrerID uint, now time.Time, keys ...string) (map[string]sendHistory, error) {
	out := map[string]sendHistory{}
	if len(keys) == 0 {
		return out, nil
	}
	var rows []InviteSend
	err := tx.Where("referrer_user_id = ? AND mailbox_key IN ? AND sent_at > ?", referrerID, keys, now.Add(-mailboxWindow)).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		h := out[row.MailboxKey]
		h.count++
		if row.SentAt.After(h.last) {
			h.last = row.SentAt
		}
		out[row.MailboxKey] = h
	}
	return out, nil
}

func mailboxAtCap(tx *gorm.DB, mailboxKey string, now time.Time) (bool, error) {
	var n int64
	err := tx.Model(&InviteSend{}).
		Where("mailbox_key = ? AND delivered AND sent_at > ?", mailboxKey, now.Add(-mailboxWindow)).Count(&n).Error
	return n >= MaxPerMailbox, err
}

// checkQuota returns a *limitError when another send would exceed the daily or
// the monthly limit. When both apply it reports the one that lasts longer.
func checkQuota(tx *gorm.DB, referrerID uint, now time.Time) error {
	var worst *limitError
	for _, rule := range []struct {
		code   string
		limit  int64
		window time.Duration
	}{
		{"daily_limit", DailyLimit, 24 * time.Hour},
		{"monthly_limit", MonthlyLimit, 30 * 24 * time.Hour},
	} {
		inWindow := func() *gorm.DB {
			return tx.Model(&InviteSend{}).Where("referrer_user_id = ? AND sent_at > ?", referrerID, now.Add(-rule.window))
		}
		var n int64
		if err := inWindow().Count(&n).Error; err != nil {
			return err
		}
		if n < rule.limit {
			continue
		}
		// Room opens when the (n-limit+1)th oldest row leaves the window.
		var row InviteSend
		if err := inWindow().Order("sent_at ASC").Offset(int(n - rule.limit)).Take(&row).Error; err != nil {
			return err
		}
		if wait := row.SentAt.Add(rule.window).Sub(now); worst == nil || wait > worst.retryAfter {
			worst = &limitError{code: rule.code, retryAfter: wait}
		}
	}
	if worst != nil {
		return worst
	}
	return nil
}

// activeInvite returns the referrer's non-cancelled row for a mailbox, or nil.
func activeInvite(tx *gorm.DB, referrerID uint, mailboxKey string) (*Invite, error) {
	var inv Invite
	err := tx.Where("referrer_user_id = ? AND mailbox_key = ? AND status <> ?", referrerID, mailboxKey, StatusCancelled).Take(&inv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &inv, nil
}

func ownedInvite(tx *gorm.DB, referrerID, id uint) (*Invite, error) {
	var inv Invite
	err := tx.Where("id = ? AND referrer_user_id = ?", id, referrerID).Take(&inv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	return &inv, nil
}

func isSuppressed(tx *gorm.DB, emailHash string) (bool, error) {
	var n int64
	err := tx.Model(&Suppression{}).Where("email_hash = ?", emailHash).Count(&n).Error
	return n > 0, err
}

func recordSend(tx *gorm.DB, inv *Invite, now time.Time, delivered bool) error {
	return tx.Create(&InviteSend{InviteID: inv.ID, ReferrerUserID: inv.ReferrerUserID, MailboxKey: inv.MailboxKey, SentAt: now, Delivered: delivered}).Error
}
