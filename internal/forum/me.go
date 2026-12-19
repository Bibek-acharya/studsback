package forum

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxTitleRunes   = 120
	minPublishRunes = 5
	maxTags         = 5
	maxTagRunes     = 30
	maxDrafts       = 50
	myPostsPageSize = 20
	defaultPostType = "Discussion"
)

var postTypes = map[string]bool{"Discussion": true, "Question": true, "Tip": true, "Resource": true}

var (
	errInvalidPostType = errors.New("post_type must be Discussion, Question, Tip or Resource")
	errTooManyTags     = errors.New("a post can have up to 5 tags")
	errPollOptions     = errors.New("a poll needs 2 to 5 different options")
	errPollOptionLong  = errors.New("a poll option can be up to 150 characters")
	errTagTooLong      = errors.New("a tag can be up to 30 characters")
	errDraftNotFound   = errors.New("draft not found")
	errDraftLimit      = errors.New("you can keep up to 50 drafts")
	errDraftTitle      = errors.New("a draft needs a title of up to 120 characters")
	errPublishTitle    = errors.New("a title needs 5 to 120 characters")
	errNotJoined       = errors.New("you must join this community before posting")
	errNoCommunity     = errors.New("community not found")
	errCommentNotFound = errors.New("comment not found")
)

// ForumDraft is an unpublished post. Drafts live in their own table so that no
// query over forum_posts, present or future, can expose one.
type ForumDraft struct {
	ID          uint      `gorm:"primarykey" json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	UserID      uint      `gorm:"not null;index" json:"-"`
	CommunityID uint      `json:"community_id"`
	PostType    string    `gorm:"type:varchar(20);not null;default:'Discussion'" json:"post_type"`
	Title       string    `gorm:"not null" json:"title"`
	Content     string    `gorm:"type:text" json:"content"`
	Tags        []string  `gorm:"serializer:json;type:text" json:"tags"`
	ImageURL    string    `json:"image_url"`
	VideoURL    string    `json:"video_url"`
	// PollOptions holds the poll's choices (none for a plain post).
	PollOptions []string `gorm:"serializer:json;type:text" json:"poll_options"`
}

type DraftRequest struct {
	CommunityID uint     `json:"community_id"`
	PostType    string   `json:"post_type"`
	Title       string   `json:"title"`
	Content     string   `json:"content"`
	Tags        []string `json:"tags"`
	ImageURL    string   `json:"image_url"`
	VideoURL    string   `json:"video_url"`
	PollOptions []string `json:"poll_options"`
}

type MyPostTotals struct {
	Posts    int64 `json:"posts"`
	Upvotes  int64 `json:"upvotes"`
	Comments int64 `json:"comments"`
}

func normalizePostType(t string) (string, error) {
	if t == "" {
		return defaultPostType, nil
	}
	if !postTypes[t] {
		return "", errInvalidPostType
	}
	return t, nil
}

func normalizeTags(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range in {
		tag := strings.ToLower(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(raw), "#")))
		if tag == "" || seen[tag] {
			continue
		}
		if utf8.RuneCountInString(tag) > maxTagRunes {
			return nil, errTagTooLong
		}
		seen[tag] = true
		out = append(out, tag)
	}
	if len(out) > maxTags {
		return nil, errTooManyTags
	}
	return out, nil
}

const (
	minPollOptions     = 2
	maxPollOptions     = 5
	maxPollOptionRunes = 150
)

// normalizePoll trims the options, drops blanks and case-insensitive
// duplicates, and requires 2 to 5 of them. No options at all means "not a
// poll" and is valid.
func normalizePoll(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range in {
		opt := strings.TrimSpace(raw)
		if opt == "" {
			continue
		}
		if utf8.RuneCountInString(opt) > maxPollOptionRunes {
			return nil, errPollOptionLong
		}
		key := strings.ToLower(opt)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, opt)
	}
	if len(out) == 0 && len(in) == 0 {
		return out, nil
	}
	if len(out) < minPollOptions || len(out) > maxPollOptions {
		return nil, errPollOptions
	}
	return out, nil
}

// cleanTagFilter normalises a tag from a query string the way stored tags are
// ("#NEB " -> "neb"). Anything that is not a single valid tag becomes "", which
// means "no filter" rather than an error.
func cleanTagFilter(raw string) string {
	tags, err := normalizeTags([]string{raw})
	if err != nil || len(tags) != 1 {
		return ""
	}
	return tags[0]
}

func (s *Service) draftFromRequest(d *ForumDraft, req DraftRequest) error {
	title := strings.TrimSpace(req.Title)
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		return errDraftTitle
	}
	postType, err := normalizePostType(req.PostType)
	if err != nil {
		return err
	}
	tags, err := normalizeTags(req.Tags)
	if err != nil {
		return err
	}
	poll, err := normalizePoll(req.PollOptions)
	if err != nil {
		return err
	}
	d.CommunityID, d.PostType, d.Title, d.Content, d.Tags, d.ImageURL = req.CommunityID, postType, title, req.Content, tags, req.ImageURL
	d.VideoURL, d.PollOptions = req.VideoURL, poll
	return nil
}

func (s *Service) ListDrafts(userID uint) ([]ForumDraft, error) {
	drafts := []ForumDraft{}
	err := s.repo.db.Where("user_id = ?", userID).Order("updated_at DESC, id DESC").Find(&drafts).Error
	return drafts, err
}

func (s *Service) CreateDraft(userID uint, req DraftRequest) (*ForumDraft, error) {
	d := &ForumDraft{UserID: userID}
	if err := s.draftFromRequest(d, req); err != nil {
		return nil, err
	}
	var n int64
	if err := s.repo.db.Model(&ForumDraft{}).Where("user_id = ?", userID).Count(&n).Error; err != nil {
		return nil, err
	}
	if n >= maxDrafts {
		return nil, errDraftLimit
	}
	return d, s.repo.db.Create(d).Error
}

func (s *Service) ownDraft(db *gorm.DB, userID, id uint) (*ForumDraft, error) {
	var d ForumDraft
	err := db.Where("id = ? AND user_id = ?", id, userID).First(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errDraftNotFound
	}
	return &d, err
}

func (s *Service) UpdateDraft(userID, id uint, req DraftRequest) (*ForumDraft, error) {
	var out *ForumDraft
	var previous, previousVideo string
	err := s.repo.db.Transaction(func(tx *gorm.DB) error {
		d, err := s.ownDraft(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, id)
		if err != nil {
			return err
		}
		previous, previousVideo = d.ImageURL, d.VideoURL
		if err := s.draftFromRequest(d, req); err != nil {
			return err
		}
		if err := tx.Save(d).Error; err != nil {
			return err
		}
		out = d
		return nil
	})
	if err != nil {
		return nil, err
	}
	// After the commit, so the reference check no longer sees the old value.
	if previous != out.ImageURL {
		s.deletePostFiles(ForumPost{ImageURL: previous})
	}
	if previousVideo != out.VideoURL {
		s.deletePostFiles(ForumPost{VideoURL: previousVideo})
	}
	return out, nil
}

func (s *Service) DeleteDraft(userID, id uint) error {
	d, err := s.ownDraft(s.repo.db, userID, id)
	if err != nil {
		return err
	}
	res := s.repo.db.Where("id = ? AND user_id = ?", id, userID).Delete(&ForumDraft{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errDraftNotFound
	}
	s.deletePostFiles(ForumPost{ImageURL: d.ImageURL, VideoURL: d.VideoURL})
	return nil
}

// PublishDraft turns a draft into a post. The draft row is locked and removed
// in the same transaction, so a double click or a retry cannot post twice.
func (s *Service) PublishDraft(userID, id uint) (*PostResponse, error) {
	var postID uint
	err := s.repo.db.Transaction(func(tx *gorm.DB) error {
		d, err := s.ownDraft(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, id)
		if err != nil {
			return err
		}
		if n := utf8.RuneCountInString(d.Title); n < minPublishRunes || n > maxTitleRunes {
			return errPublishTitle
		}
		var community ForumCommunity
		q := tx.Where("id = ?", d.CommunityID)
		if d.CommunityID == 0 {
			q = tx.Where("name = ?", "General")
		}
		if err := q.First(&community).Error; err != nil {
			return errNoCommunity
		}
		if !community.IsGeneral {
			var member ForumCommunityMember
			if tx.Where("community_id = ? AND user_id = ?", community.ID, userID).First(&member).Error != nil {
				return errNotJoined
			}
		}
		pollJSON, _ := json.Marshal(d.PollOptions)
		post := ForumPost{UserID: userID, CommunityID: community.ID, Category: "General", PostType: d.PostType, Title: d.Title, Content: d.Content, Tags: d.Tags, ImageURL: d.ImageURL, VideoURL: d.VideoURL}
		if len(d.PollOptions) > 0 {
			post.PollOptions, post.IsPoll = string(pollJSON), true
		}
		if err := tx.Create(&post).Error; err != nil {
			return err
		}
		postID = post.ID
		return tx.Delete(d).Error
	})
	if err != nil {
		return nil, err
	}
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return nil, err
	}
	s.setSinglePostMemberStatus(post, userID)
	resp := mapPostToResponse(*post)
	return &resp, nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (s *Service) MyPosts(userID uint, q, sort, communityID string, page int) ([]PostResponse, bool, MyPostTotals, error) {
	var totals MyPostTotals
	if err := s.repo.db.Model(&ForumPost{}).Where("user_id = ?", userID).
		Select("COUNT(*) AS posts, COALESCE(SUM(upvotes), 0) AS upvotes, COALESCE(SUM(comment_count), 0) AS comments").
		Scan(&totals).Error; err != nil {
		return nil, false, totals, err
	}

	query := s.repo.db.Model(&ForumPost{}).Where("user_id = ?", userID)
	if q = strings.TrimSpace(q); q != "" {
		like := "%" + likeEscaper.Replace(q) + "%"
		query = query.Where("title ILIKE ? OR content ILIKE ? OR tags ILIKE ?", like, like, like)
	}
	if id, err := ParseUint(communityID); err == nil && id > 0 {
		query = query.Where("community_id = ?", id)
	}
	order := "created_at DESC, id DESC"
	switch sort {
	case "upvoted":
		order = "upvotes DESC, id DESC"
	case "discussed":
		order = "comment_count DESC, id DESC"
	}
	var posts []ForumPost
	if err := query.Preload("User").Preload("Community").Order(order).
		Offset((page - 1) * myPostsPageSize).Limit(myPostsPageSize + 1).Find(&posts).Error; err != nil {
		return nil, false, totals, err
	}
	hasMore := len(posts) > myPostsPageSize
	if hasMore {
		posts = posts[:myPostsPageSize]
	}

	liked := map[uint]bool{}
	votes, _ := s.repo.GetVotesByUserID(userID)
	for _, v := range votes {
		if v.Vote == 1 {
			liked[v.PostID] = true
		}
	}
	saved := map[uint]bool{}
	var saves []ForumSave
	s.repo.db.Where("user_id = ?", userID).Find(&saves)
	for _, sv := range saves {
		saved[sv.PostID] = true
	}
	s.attachPollState(posts, userID)
	out := make([]PostResponse, 0, len(posts))
	for _, p := range posts {
		p.IsLiked, p.IsSaved = liked[p.ID], saved[p.ID]
		out = append(out, mapPostToResponse(p))
	}
	return out, hasMore, totals, nil
}

func (s *Service) DeleteOwnComment(userID, commentID uint) (int64, error) {
	comment, err := s.repo.GetCommentByID(commentID)
	if err != nil || comment.UserID != userID {
		return 0, errCommentNotFound
	}
	_, deleted, err := s.repo.DeleteCommentTree(commentID)
	return deleted, err
}
