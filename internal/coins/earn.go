// The earn and redeem rules behind the student coins page.
//
// Every limit is enforced the way ForumPostAward does it: a period has a fixed
// number of idempotency keys, and the journal's unique key admits one payment
// into each, however many requests race.
package coins

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Reason codes for the earn ways beyond profile, referral, upload and post.
const (
	ReasonCheckIn        = "DAILY_CHECKIN"
	ReasonStreakBonus    = "STREAK_BONUS"
	ReasonCollegeID      = "COLLEGE_VERIFIED"
	ReasonPastPaper      = "PAST_PAPER_APPROVED"
	ReasonAnswerAccepted = "ANSWER_ACCEPTED"
	ReasonCollegeReview  = "COLLEGE_REVIEW"
	ReasonMockFinished   = "MOCK_FINISHED"
	ReasonMockHighScore  = "MOCK_HIGH_SCORE"
	ReasonVideoWatched   = "VIDEO_WATCHED"
	ReasonRewardRedeem   = "REWARD_REDEEM"
)

const streakDays = 7

func init() {
	add := func(reason string, amount func(EconomyConfig) int64) {
		grantSpecs[reason] = grantSpec{
			amount:     amount,
			bucket:     BucketEarned,
			expiryDays: func(c EconomyConfig) int64 { return c.Expiry.EarnedDays },
		}
	}
	add(ReasonCheckIn, func(c EconomyConfig) int64 { return c.Awards.CheckIn })
	add(ReasonStreakBonus, func(c EconomyConfig) int64 { return c.Awards.StreakBonus })
	add(ReasonCollegeID, func(c EconomyConfig) int64 { return c.Awards.CollegeVerified })
	add(ReasonPastPaper, func(c EconomyConfig) int64 { return c.Awards.PastPaperApproved })
	add(ReasonAnswerAccepted, func(c EconomyConfig) int64 { return c.Awards.AnswerAccepted })
	add(ReasonCollegeReview, func(c EconomyConfig) int64 { return c.Awards.CollegeReview })
	add(ReasonMockFinished, func(c EconomyConfig) int64 { return c.Awards.MockFinished })
	add(ReasonMockHighScore, func(c EconomyConfig) int64 { return c.Awards.MockHighScore })
	add(ReasonVideoWatched, func(c EconomyConfig) int64 { return c.Awards.VideoWatched })
}

// grantSlot pays reason into the first free key. It returns 0 when every slot is
// taken, the event was already paid, or the award is configured to 0.
func (l *Ledger) grantSlot(ctx context.Context, userID uint, reason string, keys []string, refType string, refID uint64) (int64, error) {
	if l == nil || l.config == nil {
		return 0, ErrNoDatabase
	}
	cfg, err := l.config.Load()
	if err != nil {
		return 0, err
	}
	spec, ok := grantSpecs[reason]
	if !ok {
		return 0, ErrInvalidArgument
	}
	if spec.amount(cfg) <= 0 {
		return 0, nil
	}
	req := GrantRequest{UserID: userID, ReasonCode: reason, CreatedBy: "system:earn"}
	if refType != "" {
		req.RefType, req.RefID = &refType, &refID
	}
	for _, key := range keys {
		req.IdempotencyKey = key
		grant, err := l.Grant(ctx, req)
		switch {
		case errors.Is(err, ErrIdempotencyKeyReuse):
			continue // another event holds this slot
		case err != nil:
			return 0, err
		case grant.Replayed:
			return 0, nil
		default:
			return grant.Amount, nil
		}
	}
	return 0, nil
}

func nepalDay(t time.Time) string { return t.In(nepalTime).Format("2006-01-02") }

func daySlots(prefix string, userID uint, day string, n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("%s:%d:%s:%d", prefix, userID, day, i+1)
	}
	return keys
}

// ── events other modules report ──────────────────────────────────────────────

// Earner is what other modules call when a student does something that pays.
// Errors are returned for logging; no caller fails its own action over one.
type Earner struct {
	ledger *Ledger
	now    func() time.Time
}

func NewEarner(ledger *Ledger) *Earner { return &Earner{ledger: ledger, now: time.Now} }

// MockSubmitted pays for finishing a test (at least half answered) and again for
// scoring above 80%, two of each a day. A retake of the same test does not pay
// again the same day.
func (e *Earner) MockSubmitted(ctx context.Context, userID, testID uint, percent float64, answered, total int) error {
	if total == 0 || answered*2 < total {
		return nil
	}
	day := nepalDay(e.now())
	pay := func(reason, prefix string) error {
		// The ref is the test, so the slot fingerprint tells tests apart.
		_, err := e.ledger.grantSlot(ctx, userID, reason, daySlots(prefix, userID, day, 2), RefMockTest, uint64(testID))
		return err
	}
	if err := pay(ReasonMockFinished, "mock-finished"); err != nil {
		return err
	}
	if percent > 80 {
		return pay(ReasonMockHighScore, "mock-score")
	}
	return nil
}

// CollegeReviewed pays once per reviewed college, institution or university.
func (e *Earner) CollegeReviewed(ctx context.Context, userID uint, subject string) error {
	_, err := e.ledger.grantSlot(ctx, userID, ReasonCollegeReview,
		[]string{fmt.Sprintf("review:%d:%s", userID, subject)}, "", 0)
	return err
}

// AnswerAccepted pays the answer's author, once per question and three a day.
func (e *Earner) AnswerAccepted(ctx context.Context, userID, postID uint) error {
	var paid int64
	day := nepalDay(e.now())
	prefix := fmt.Sprintf("answer:%d:", userID)
	since, _ := time.ParseInLocation("2006-01-02", day, nepalTime)
	if err := e.ledger.repo.db.WithContext(ctx).Model(&CoinJournal{}).
		Where("idempotency_key LIKE ? AND created_at >= ?", prefix+"%", since.UTC()).
		Count(&paid).Error; err != nil {
		return err
	}
	if paid >= 3 {
		return nil
	}
	_, err := e.ledger.grantSlot(ctx, userID, ReasonAnswerAccepted,
		[]string{prefix + strconv.FormatUint(uint64(postID), 10)}, RefForumPost, uint64(postID))
	return err
}

// ── daily check-in ───────────────────────────────────────────────────────────

type CheckInStatus struct {
	// Day is the position in the seven-day cycle already claimed (0 to 7).
	Day     int   `json:"day"`
	Streak  int   `json:"streak"`
	Claimed bool  `json:"claimed_today"`
	Coins   int64 `json:"coins"`
	Bonus   int64 `json:"bonus"`
}

// streakFrom counts consecutive claimed days ending today, or yesterday when
// today is still open.
func streakFrom(days map[string]bool, now time.Time) (streak int, today bool) {
	cursor := now.In(nepalTime)
	today = days[nepalDay(cursor)]
	if !today {
		cursor = cursor.AddDate(0, 0, -1)
	}
	for days[nepalDay(cursor)] {
		streak++
		cursor = cursor.AddDate(0, 0, -1)
	}
	return streak, today
}

func cycleDay(streak int, claimedToday bool) int {
	day := streak % streakDays
	if day == 0 && streak > 0 && claimedToday {
		return streakDays
	}
	return day
}

func (e *Earner) checkInDays(ctx context.Context, userID uint) (map[string]bool, error) {
	var keys []string
	// shortcut: a streak is read over the last 400 claims; longer ones read as 400.
	err := e.ledger.repo.db.WithContext(ctx).Model(&CoinJournal{}).
		Where("idempotency_key LIKE ?", fmt.Sprintf("checkin:%d:%%", userID)).
		Order("created_at DESC").Limit(400).Pluck("idempotency_key", &keys).Error
	days := make(map[string]bool, len(keys))
	for _, k := range keys {
		parts := strings.Split(k, ":")
		if len(parts) >= 3 {
			days[parts[2]] = true
		}
	}
	return days, err
}

func (e *Earner) CheckInStatus(ctx context.Context, userID uint) (CheckInStatus, error) {
	cfg, err := e.ledger.config.Load()
	if err != nil {
		return CheckInStatus{}, err
	}
	days, err := e.checkInDays(ctx, userID)
	if err != nil {
		return CheckInStatus{}, err
	}
	streak, today := streakFrom(days, e.now())
	return CheckInStatus{Day: cycleDay(streak, today), Streak: streak, Claimed: today,
		Coins: cfg.Awards.CheckIn, Bonus: cfg.Awards.StreakBonus}, nil
}

// CheckIn claims today. Claiming twice pays once.
func (e *Earner) CheckIn(ctx context.Context, userID uint) (CheckInStatus, error) {
	day := nepalDay(e.now())
	if _, err := e.ledger.grantSlot(ctx, userID, ReasonCheckIn,
		[]string{fmt.Sprintf("checkin:%d:%s", userID, day)}, "", 0); err != nil {
		return CheckInStatus{}, err
	}
	status, err := e.CheckInStatus(ctx, userID)
	if err != nil {
		return CheckInStatus{}, err
	}
	// Paid on every seventh day; the dated key makes a retry after a failure safe.
	if status.Day == streakDays {
		if _, err := e.ledger.grantSlot(ctx, userID, ReasonStreakBonus,
			[]string{fmt.Sprintf("streak:%d:%s", userID, day)}, "", 0); err != nil {
			return status, err
		}
	}
	return status, nil
}

// ── rewards ──────────────────────────────────────────────────────────────────

// Reward codes. Staff deliver each one and record how on the redemption.
const (
	RewardMockPack    = "mock_pack"
	RewardPaperBundle = "paper_bundle"
	RewardCounselling = "priority_counselling"
	RewardNotebook    = "notebook"
)

func (r RewardConfig) price(code string) (int64, bool) {
	switch code {
	case RewardMockPack:
		return r.MockPack, true
	case RewardPaperBundle:
		return r.PaperBundle, true
	case RewardCounselling:
		return r.Counselling, true
	case RewardNotebook:
		return r.Notebook, true
	}
	return 0, false
}
