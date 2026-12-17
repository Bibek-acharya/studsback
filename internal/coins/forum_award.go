package coins

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// forumPaidPostsPerDay bounds how many published posts pay a student in one day.
const forumPaidPostsPerDay = 3

// nepalTime is Asia/Kathmandu as a fixed offset (no DST), so the day boundary
// does not depend on the host having tzdata.
var nepalTime = time.FixedZone("Asia/Kathmandu", 5*3600+45*60)

// ForumPostAward pays a student for publishing a forum post.
//
// The daily cap lives in the idempotency keys: a day has
// forumPaidPostsPerDay keys per student, and the journal's unique key admits
// one post into each, however many publishes race. Deleting a post does not
// free its key.
type ForumPostAward struct {
	ledger *Ledger
	now    func() time.Time
}

func NewForumPostAward(ledger *Ledger) *ForumPostAward {
	return &ForumPostAward{ledger: ledger, now: time.Now}
}

// GrantForumPost returns the coins paid for this post: 0 when the day's slots
// are taken, the award is configured to 0, or the post was already paid.
func (a *ForumPostAward) GrantForumPost(ctx context.Context, userID, postID uint) (int64, error) {
	if a == nil || a.ledger == nil || a.ledger.config == nil {
		return 0, ErrNoDatabase
	}
	if userID == 0 || postID == 0 {
		return 0, ErrInvalidArgument
	}
	cfg, err := a.ledger.config.Load()
	if err != nil {
		return 0, err
	}
	if cfg.Awards.ForumPost <= 0 {
		return 0, nil
	}

	refType := RefForumPost
	refID := uint64(postID)
	day := a.now().In(nepalTime).Format("2006-01-02")
	for slot := 1; slot <= forumPaidPostsPerDay; slot++ {
		grant, err := a.ledger.Grant(ctx, GrantRequest{
			UserID:         userID,
			ReasonCode:     ReasonForumPost,
			IdempotencyKey: fmt.Sprintf("forum-post:%d:%s:%d", userID, day, slot),
			RefType:        &refType,
			RefID:          &refID,
			CreatedBy:      "system:forum_award",
			Metadata: map[string]any{
				"award":          "forum_post",
				"post_id":        postID,
				"earning_reason": "You published a post in the campus forum.",
			},
		})
		switch {
		case errors.Is(err, ErrIdempotencyKeyReuse):
			continue // another post holds this slot
		case err != nil:
			return 0, err
		case grant.Replayed:
			return 0, nil // this post already holds this slot
		default:
			return grant.Amount, nil
		}
	}
	return 0, nil
}
