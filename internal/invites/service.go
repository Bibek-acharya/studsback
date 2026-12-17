package invites

import (
	"context"
	"errors"
	"log"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Deps are the service's collaborators outside its own tables. None of them
// may log an invitee address or a note.
type Deps struct {
	// Link is the student's own referral link, or "" if they have none yet.
	Link        func(ctx context.Context, userID uint) (string, error)
	FirstName   func(ctx context.Context, userID uint) (string, error)
	OwnEmail    func(ctx context.Context, userID uint) (string, error)
	Enqueue     func(to, subject, html string) error
	QueueReady  func() bool
	Tokens      *Tokens
	FrontendURL string
	Now         func() time.Time
}

// apiError is a refusal the caller is told about, with its HTTP status and
// machine-readable code.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string { return e.code }

var (
	errNoAddresses = &apiError{400, "no_addresses", "Enter at least one email address"}
	errTooMany     = &apiError{400, "too_many", "You can invite up to 10 addresses at a time"}
	errNoteTooLong = &apiError{400, "note_too_long", "The note can be at most 200 characters"}
	errNoteHasLink = &apiError{400, "note_has_link", "The note cannot contain links or web addresses"}
	errOwnEmail    = &apiError{400, "own_email", "You cannot invite your own email address"}
	errNotFound    = &apiError{404, "not_found", "Invite not found"}
	errNotPending  = &apiError{409, "not_pending", "This invite is no longer pending"}
	errExpired     = &apiError{409, "expired", "This invite has expired"}
	errMaxSends    = &apiError{409, "max_sends", "This invite has been sent the maximum number of times"}
	errCooldown    = &apiError{409, "cooldown", "This invite was sent in the last 24 hours"}
	errUnavailable = &apiError{503, "unavailable", "Email invites are unavailable right now, please try again later"}
)

type limitError struct {
	code       string
	retryAfter time.Duration
}

func (e *limitError) Error() string { return e.code }

type Service struct {
	db   *gorm.DB
	deps Deps
}

func NewService(db *gorm.DB, deps Deps) *Service {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if db != nil {
		// gorm's default logger prints bound parameters for slow and failed
		// queries, and here those are invitee addresses and notes.
		db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	}
	return &Service{db: db, deps: deps}
}

// enabled reports whether the service may be exposed. Tokens signs with an
// empty secret too, which would make opt-out tokens forgeable.
func (s *Service) enabled() bool {
	return s != nil && s.deps.Tokens != nil && len(s.deps.Tokens.secret) > 0
}

// logFailure records that stage failed without the error text, which can
// quote an address or a note.
func logFailure(stage string, referrerID uint, err error) {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		log.Printf("invites: %s failed for user %d (sqlstate %s)", stage, referrerID, pgErr.SQLState())
		return
	}
	log.Printf("invites: %s failed for user %d (%T)", stage, referrerID, err)
}

// sender is what every outgoing mail of one request has in common.
type sender struct {
	firstName   string
	link        string
	frontendURL string
}

func (s *Service) sender(ctx context.Context, userID uint) (sender, error) {
	frontend := strings.TrimRight(strings.TrimSpace(s.deps.FrontendURL), "/")
	if !s.deps.QueueReady() || frontend == "" {
		return sender{}, errUnavailable
	}
	link, err := s.deps.Link(ctx, userID)
	if err != nil {
		logFailure("referral link lookup", userID, err)
		return sender{}, errUnavailable
	}
	if link == "" {
		return sender{}, errUnavailable
	}
	name, err := s.deps.FirstName(ctx, userID)
	if err != nil {
		logFailure("sender name lookup", userID, err)
		return sender{}, errUnavailable
	}
	return sender{firstName: name, link: link, frontendURL: frontend}, nil
}

func (s *Service) enqueue(from sender, to, note string, now time.Time) error {
	token := s.deps.Tokens.Sign(s.suppressionHash(to), now)
	subject, body := buildEmail(from.firstName, note, from.link, from.frontendURL+"/invite/opt-out?token="+url.QueryEscape(token))
	return s.deps.Enqueue(to, subject, body)
}

// suppressionHash is what an opt-out suppresses: the mailbox, not one spelling
// of its address.
func (s *Service) suppressionHash(email string) string {
	return s.deps.Tokens.EmailHash(MailboxKey(email))
}

// mayMail reports whether mail to email is allowed by the opt-out list and the
// per-mailbox cap. It takes the mailbox lock, which holds until tx ends.
func (s *Service) mayMail(tx *gorm.DB, email string, now time.Time) (bool, error) {
	key := MailboxKey(email)
	if err := lockMailbox(tx, key); err != nil {
		return false, err
	}
	suppressed, err := isSuppressed(tx, s.suppressionHash(email))
	if err != nil || suppressed {
		return false, err
	}
	atCap, err := mailboxAtCap(tx, key, now)
	return err == nil && !atCap, err
}

// locked runs fn in a transaction holding the referrer's lock. The request's
// cancellation is detached: a client hanging up between the enqueue and the
// commit would otherwise get its mail sent with no ledger row to count it.
func (s *Service) locked(ctx context.Context, referrerID uint, fn func(tx *gorm.DB) error) error {
	return s.db.WithContext(context.WithoutCancel(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := lockReferrer(tx, referrerID); err != nil {
			return err
		}
		return fn(tx)
	})
}

type outcome int

const (
	outcomeSent outcome = iota
	outcomeSkipped
	outcomeAlreadyInvited
)

func (s *Service) Send(ctx context.Context, userID uint, emails []string, note string) (*SendResult, error) {
	valid, invalid := ParseAddresses(emails)
	if len(valid)+len(invalid) == 0 {
		return nil, errNoAddresses
	}
	if len(valid)+len(invalid) > MaxPerRequest {
		return nil, errTooMany
	}
	// Postgres text cannot hold NUL.
	note = strings.TrimSpace(strings.ReplaceAll(note, "\x00", ""))
	if utf8.RuneCountInString(note) > MaxNoteRunes {
		return nil, errNoteTooLong
	}
	if noteHasLink(note) {
		return nil, errNoteHasLink
	}
	own, err := s.deps.OwnEmail(ctx, userID)
	if err != nil {
		logFailure("own address lookup", userID, err)
		return nil, err
	}
	own = strings.ToLower(strings.TrimSpace(own))
	for _, email := range valid {
		if email == own {
			return nil, errOwnEmail
		}
	}
	from, err := s.sender(ctx, userID)
	if err != nil {
		return nil, err
	}

	res := &SendResult{AlreadyInvited: []string{}, Invalid: append([]string{}, invalid...)}
	var limited *limitError
	for _, email := range valid {
		out, err := s.sendOne(ctx, userID, from, email, note)
		if err != nil {
			var le *limitError
			if errors.As(err, &le) {
				limited = le
			} else {
				logFailure("send", userID, err)
			}
			res.Failed++
			continue
		}
		switch out {
		case outcomeSent:
			res.Sent++
		case outcomeSkipped:
			res.Skipped++
		case outcomeAlreadyInvited:
			res.AlreadyInvited = append(res.AlreadyInvited, email)
		}
	}
	if limited != nil && res.Sent == 0 {
		return nil, limited
	}
	return res, nil
}

func (s *Service) sendOne(ctx context.Context, userID uint, from sender, email, note string) (outcome, error) {
	out := outcomeSent
	err := s.locked(ctx, userID, func(tx *gorm.DB) error {
		now := s.deps.Now().UTC()
		key := MailboxKey(email)
		existing, err := activeInvite(tx, userID, key)
		if err != nil {
			return err
		}
		if existing != nil && !expired(*existing, now) {
			out = outcomeAlreadyInvited
			return nil
		}
		// Counted on the ledger, so cancelling and inviting again does not
		// reset the cooldown or the cap.
		history, err := historyFor(tx, userID, now, key)
		if err != nil {
			return err
		}
		if h := history[key]; h.count >= MaxSends || h.coolingDown(now) {
			out = outcomeAlreadyInvited
			return nil
		}
		// Before the suppression check, so a student with no quota left cannot
		// keep probing which addresses have opted out.
		if err := checkQuota(tx, userID, now); err != nil {
			return err
		}
		allowed, err := s.mayMail(tx, email, now)
		if err != nil {
			return err
		}
		if !allowed {
			out = outcomeSkipped
			return nil
		}
		if existing != nil {
			if err := tx.Model(existing).Update("status", StatusCancelled).Error; err != nil {
				return err
			}
		}
		inv := &Invite{
			ReferrerUserID:  userID,
			EmailNormalized: email,
			MailboxKey:      key,
			Note:            note,
			Status:          StatusPending,
			SendCount:       1,
			LastSentAt:      now,
			CreatedAt:       now,
			ExpiresAt:       now.Add(InviteTTL),
		}
		if err := tx.Create(inv).Error; err != nil {
			return err
		}
		if err := recordSend(tx, inv, now, true); err != nil {
			return err
		}
		// Last, so everything that can refuse has refused before mail leaves.
		return s.enqueue(from, email, note, now)
	})
	return out, err
}

func (s *Service) List(ctx context.Context, userID uint) ([]InviteView, error) {
	var rows []Invite
	err := s.db.WithContext(ctx).
		Where("referrer_user_id = ? AND status <> ?", userID, StatusCancelled).
		Order("created_at DESC, id DESC").Find(&rows).Error
	if err != nil {
		logFailure("list", userID, err)
		return nil, err
	}
	now := s.deps.Now().UTC()
	keys := make([]string, 0, len(rows))
	for _, inv := range rows {
		keys = append(keys, inv.MailboxKey)
	}
	history, err := historyFor(s.db.WithContext(ctx), userID, now, keys...)
	if err != nil {
		logFailure("list history", userID, err)
		return nil, err
	}
	out := make([]InviteView, 0, len(rows))
	for _, inv := range rows {
		out = append(out, viewOf(inv, history[inv.MailboxKey], now))
	}
	return out, nil
}

func (s *Service) Resend(ctx context.Context, userID, id uint) (*InviteView, error) {
	// Ownership first, so someone else's id is 404 whatever else is wrong.
	if _, err := ownedInvite(s.db.WithContext(ctx), userID, id); err != nil {
		if !errors.Is(err, errNotFound) {
			logFailure("resend lookup", userID, err)
		}
		return nil, err
	}
	from, err := s.sender(ctx, userID)
	if err != nil {
		return nil, err
	}
	var view InviteView
	err = s.locked(ctx, userID, func(tx *gorm.DB) error {
		now := s.deps.Now().UTC()
		inv, err := ownedInvite(tx, userID, id)
		if err != nil {
			return err
		}
		history, err := historyFor(tx, userID, now, inv.MailboxKey)
		if err != nil {
			return err
		}
		hist := history[inv.MailboxKey]
		switch {
		case inv.Status != StatusPending:
			return errNotPending
		case expired(*inv, now):
			return errExpired
		case inv.SendCount >= MaxSends || hist.count >= MaxSends:
			return errMaxSends
		case now.Sub(inv.LastSentAt) < ResendCooldown || hist.coolingDown(now):
			return errCooldown
		}
		if err := checkQuota(tx, userID, now); err != nil {
			return err
		}
		allowed, err := s.mayMail(tx, inv.EmailNormalized, now)
		if err != nil {
			return err
		}
		inv.SendCount++
		inv.LastSentAt = now
		if err := tx.Model(inv).Updates(map[string]any{"send_count": inv.SendCount, "last_sent_at": now}).Error; err != nil {
			return err
		}
		if err := recordSend(tx, inv, now, allowed); err != nil {
			return err
		}
		view = viewOf(*inv, sendHistory{count: hist.count + 1, last: now}, now)
		// A suppressed or over-cap mailbox gets no mail, but the resend is
		// recorded like any other so the sender cannot tell the difference.
		if !allowed {
			return nil
		}
		if err := s.enqueue(from, inv.EmailNormalized, inv.Note, now); err != nil {
			logFailure("resend enqueue", userID, err)
			return errUnavailable
		}
		return nil
	})
	if err != nil {
		var ae *apiError
		var le *limitError
		if !errors.As(err, &ae) && !errors.As(err, &le) {
			logFailure("resend", userID, err)
		}
		return nil, err
	}
	return &view, nil
}

func (s *Service) Cancel(ctx context.Context, userID, id uint) error {
	err := s.locked(ctx, userID, func(tx *gorm.DB) error {
		inv, err := ownedInvite(tx, userID, id)
		if err != nil {
			return err
		}
		if inv.Status != StatusPending {
			return errNotPending
		}
		return tx.Model(inv).Update("status", StatusCancelled).Error
	})
	var ae *apiError
	if err != nil && !errors.As(err, &ae) {
		logFailure("cancel", userID, err)
	}
	return err
}
