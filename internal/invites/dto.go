package invites

import "time"

type sendRequest struct {
	Emails []string `json:"emails"`
	Note   string   `json:"note"`
}

// SendResult is the per-address outcome of one send request. Only addresses
// the caller typed appear in it.
type SendResult struct {
	Sent           int      `json:"sent"`
	Skipped        int      `json:"skipped"`
	Failed         int      `json:"failed"`
	AlreadyInvited []string `json:"already_invited"`
	Invalid        []string `json:"invalid"`
}

// StatusExpired is derived for display and never stored.
const StatusExpired = "expired"

// InviteView is one invite as its sender sees it.
type InviteView struct {
	ID               uint       `json:"id"`
	Email            string     `json:"email"`
	Status           string     `json:"status"`
	CreatedAt        time.Time  `json:"created_at"`
	LastSentAt       time.Time  `json:"last_sent_at"`
	CanResend        bool       `json:"can_resend"`
	JoinedAt         *time.Time `json:"joined_at"`
	JoinedReferralID *uint      `json:"joined_referral_id"`
}

func expired(inv Invite, now time.Time) bool {
	return inv.Status == StatusPending && !now.Before(inv.ExpiresAt)
}

// viewOf renders inv; hist is its sender's history with its mailbox, which
// can refuse a resend that the row alone would allow.
func viewOf(inv Invite, hist sendHistory, now time.Time) InviteView {
	v := InviteView{
		ID:               inv.ID,
		Email:            inv.EmailNormalized,
		Status:           inv.Status,
		CreatedAt:        inv.CreatedAt.UTC(),
		LastSentAt:       inv.LastSentAt.UTC(),
		JoinedReferralID: inv.JoinedReferralID,
	}
	if inv.JoinedAt != nil {
		at := inv.JoinedAt.UTC()
		v.JoinedAt = &at
	}
	if expired(inv, now) {
		v.Status = StatusExpired
	}
	v.CanResend = v.Status == StatusPending && inv.SendCount < MaxSends &&
		now.Sub(inv.LastSentAt) >= ResendCooldown &&
		hist.count < MaxSends && !hist.coolingDown(now)
	return v
}
