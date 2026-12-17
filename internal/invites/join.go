package invites

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// MarkJoined marks the referrer's pending, unexpired invite to the new
// student's mailbox as joined through referralID. Having no such invite is not
// an error. The caller must only pass students whose address was verified,
// otherwise the label can be claimed by typing someone else's address.
//
// Unlike locked, the transaction honours ctx: it runs inside a signup, so the
// caller's deadline has to bound the wait for the referrer's lock.
func (s *Service) MarkJoined(ctx context.Context, referrerUserID, referredUserID, referralID uint) error {
	raw, err := s.deps.OwnEmail(ctx, referredUserID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		logFailure("joined address lookup", referrerUserID, err)
		return err
	}
	email, ok := NormalizeEmail(raw)
	if !ok {
		return nil
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The lock Cancel reads and writes under; without it a cancel can
		// overwrite the flip.
		if err := lockReferrer(tx, referrerUserID); err != nil {
			return err
		}
		now := s.deps.Now().UTC()
		return tx.Model(&Invite{}).
			Where("referrer_user_id = ? AND mailbox_key = ? AND status = ? AND expires_at > ?",
				referrerUserID, MailboxKey(email), StatusPending, now).
			Updates(map[string]any{"status": StatusJoined, "joined_referral_id": referralID, "joined_at": now}).Error
	})
	if err != nil {
		logFailure("mark joined", referrerUserID, err)
	}
	return err
}
