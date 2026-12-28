package forum

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"strconv"
	"strings"
	"time"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/utils"

	"studsphere/backend/internal/shared/storage"
)

type Service struct {
	repo          *Repository
	notifier      notification.Notifier
	deleteObject  func(key string) error
	awarder       PostAwarder
	answerAwarder AnswerAwarder
}

// PostAwarder pays a student for a published post and reports the coins paid.
type PostAwarder interface {
	GrantForumPost(ctx context.Context, userID, postID uint) (int64, error)
}

func (s *Service) WithAwarder(a PostAwarder) *Service {
	s.awarder = a
	return s
}

// awardPost never fails a publish: the post already exists, so a coin problem
// is logged and reported as nothing paid.
func (s *Service) awardPost(userID, postID uint) int64 {
	if s.awarder == nil {
		return 0
	}
	paid, err := s.awarder.GrantForumPost(context.Background(), userID, postID)
	if err != nil {
		log.Printf("forum: coin award for post %d did not complete: %v", postID, err)
		return 0
	}
	return paid
}

func NewService(repo *Repository, notifier notification.Notifier) *Service {
	return &Service{repo: repo, notifier: notifier, deleteObject: storage.DeleteObject}
}

func (s *Service) GetForumCommunities(currentUserID uint) ([]CommunityResponse, error) {
	communities, err := s.repo.GetAllCommunities()
	if err != nil {
		return nil, errors.New("failed to fetch communities")
	}

	memberMap := make(map[uint]bool)
	if currentUserID != 0 {
		memberships, err := s.repo.GetMembershipsByUserID(currentUserID)
		if err == nil {
			for _, m := range memberships {
				memberMap[m.CommunityID] = true
			}
		}
	}

	var responses []CommunityResponse
	for _, c := range communities {
		memberCount, _ := s.repo.GetMemberCount(c.ID)
		postCount, _ := s.repo.GetPostCount(c.ID)

		responses = append(responses, CommunityResponse{
			ID:          c.ID,
			Name:        c.Name,
			Description: c.Description,
			Icon:        c.Icon,
			BgColor:     c.BgColor,
			MemberCount: int(memberCount),
			IsMember:    memberMap[c.ID],
			IsGeneral:   c.IsGeneral,
			PostCount:   int(postCount),
		})
	}

	return responses, nil
}

func (s *Service) CreateForumCommunity(req CreateCommunityRequest) (*CommunityResponse, error) {
	community := &ForumCommunity{
		Name:        req.Name,
		Description: req.Description,
		Icon:        req.Icon,
		BgColor:     req.BgColor,
	}
	if err := s.repo.CreateCommunity(community); err != nil {
		return nil, errors.New("failed to create community")
	}
	return &CommunityResponse{
		ID:          community.ID,
		Name:        community.Name,
		Description: community.Description,
		Icon:        community.Icon,
		BgColor:     community.BgColor,
		MemberCount: 0,
		IsMember:    false,
		IsGeneral:   community.IsGeneral,
		PostCount:   0,
	}, nil
}

func (s *Service) UpdateForumCommunity(communityID uint, req UpdateCommunityRequest) (*CommunityResponse, error) {
	community, err := s.repo.GetCommunityByID(communityID)
	if err != nil {
		return nil, errors.New("community not found")
	}

	community.Name = req.Name
	community.Description = req.Description
	community.Icon = req.Icon
	community.BgColor = req.BgColor

	if err := s.repo.UpdateCommunity(community); err != nil {
		return nil, errors.New("failed to update community")
	}

	memberCount, _ := s.repo.GetMemberCount(communityID)
	postCount, _ := s.repo.GetPostCount(communityID)

	return &CommunityResponse{
		ID:          community.ID,
		Name:        community.Name,
		Description: community.Description,
		Icon:        community.Icon,
		BgColor:     community.BgColor,
		IsGeneral:   community.IsGeneral,
		MemberCount: int(memberCount),
		PostCount:   int(postCount),
	}, nil
}

func (s *Service) DeleteForumCommunity(communityID uint) error {
	community, err := s.repo.GetCommunityByID(communityID)
	if err != nil {
		return errors.New("community not found")
	}

	if community.IsGeneral {
		return errors.New("the General community cannot be deleted")
	}

	posts, err := s.repo.GetPostsByCommunityID(communityID)
	if err != nil {
		return errors.New("failed to fetch community posts")
	}

	for _, post := range posts {
		s.repo.DeleteCommentsByPostID(post.ID)
		s.repo.DeleteVotesByPostID(post.ID)
		s.repo.DeleteSavesByPostID(post.ID)
		s.repo.DeletePollVotesByPostID(post.ID)
		s.repo.DeleteReportsByPostID(post.ID)
		s.repo.DeleteNotInterestedByPostID(post.ID)
		if err := s.repo.HardDeletePost(post.ID); err == nil {
			s.deletePostFiles(post)
		}
	}

	if err := s.repo.DeleteMembersByCommunityID(communityID); err != nil {
		return errors.New("failed to delete community members")
	}

	if err := s.repo.DeleteCommunity(community); err != nil {
		return errors.New("failed to delete community")
	}

	return nil
}

func (s *Service) JoinForumCommunity(communityID uint, userID uint) (*CommunityResponse, error) {
	community, err := s.repo.GetCommunityByID(communityID)
	if err != nil {
		return nil, errors.New("community not found")
	}

	existing, err := s.repo.FindMembership(communityID, userID)
	var isMember bool

	if err == nil {
		s.repo.DeleteMembership(existing)
		isMember = false
	} else {
		member := &ForumCommunityMember{
			CommunityID: communityID,
			UserID:      userID,
		}
		s.repo.CreateMembership(member)
		isMember = true
	}

	memberCount, _ := s.repo.GetMemberCount(communityID)
	postCount, _ := s.repo.GetPostCount(communityID)

	return &CommunityResponse{
		ID:          community.ID,
		Name:        community.Name,
		Icon:        community.Icon,
		BgColor:     community.BgColor,
		MemberCount: int(memberCount),
		IsMember:    isMember,
		IsGeneral:   community.IsGeneral,
		PostCount:   int(postCount),
	}, nil
}

func (s *Service) GetForumPosts(category, communityID, tag string, currentUserID uint, page, limit int) ([]PostResponse, bool, error) {
	offset := (page - 1) * limit
	posts, total, err := s.repo.GetAllPosts(category, communityID, cleanTagFilter(tag), currentUserID, limit, offset)
	if err != nil {
		return nil, false, errors.New("failed to fetch posts")
	}

	hasMore := int64(offset+len(posts)) < total

	if currentUserID == 0 {
		general, err := s.repo.FindCommunityByName("General")
		if err == nil {
			filtered := []ForumPost{}
			for _, p := range posts {
				if p.CommunityID == general.ID {
					filtered = append(filtered, p)
				}
			}
			posts = filtered
		}
	}

	if currentUserID != 0 {
		votes, _ := s.repo.GetVotesByUserID(currentUserID)
		voteMap := make(map[uint]int)
		for _, v := range votes {
			voteMap[v.PostID] = v.Vote
		}

		saves, _ := s.repo.GetSavesByUserID(currentUserID)
		saveMap := make(map[uint]bool)
		for _, sv := range saves {
			saveMap[sv.PostID] = true
		}

		for i := range posts {
			vote := voteMap[posts[i].ID]
			posts[i].IsLiked = vote == 1
			posts[i].IsDisliked = vote == -1
			posts[i].IsSaved = saveMap[posts[i].ID]
		}
	}

	s.attachPollState(posts, currentUserID)

	s.setCommunityMemberStatus(posts, currentUserID)

	var responses []PostResponse
	for _, p := range posts {
		responses = append(responses, mapPostToResponse(p))
	}

	return responses, hasMore, nil
}

// attachPollState fills each poll post's per-option tallies, the vote total and
// (when userID is a signed-in user) which option that user chose.
func (s *Service) attachPollState(posts []ForumPost, currentUserID uint) {
	pollPostIDs := []uint{}
	for _, p := range posts {
		if p.IsPoll {
			pollPostIDs = append(pollPostIDs, p.ID)
		}
	}

	if len(pollPostIDs) > 0 {
		allPollVotes, _ := s.repo.GetPollVotesByPostIDs(pollPostIDs)

		pollMap := make(map[uint]map[int]int)
		pollTotalMap := make(map[uint]int)
		for _, v := range allPollVotes {
			if _, ok := pollMap[v.PostID]; !ok {
				pollMap[v.PostID] = make(map[int]int)
			}
			pollMap[v.PostID][v.OptionIdx]++
			pollTotalMap[v.PostID]++
		}

		myPollVoteMap := make(map[uint]int)
		hasVotedMap := make(map[uint]bool)
		if currentUserID != 0 {
			for _, pid := range pollPostIDs {
				v, err := s.repo.GetPollVoteByPostAndUser(pid, currentUserID)
				if err == nil {
					myPollVoteMap[v.PostID] = v.OptionIdx
					hasVotedMap[v.PostID] = true
				}
			}
		}

		for i := range posts {
			id := posts[i].ID
			if posts[i].IsPoll {
				posts[i].PollResults = pollMap[id]
				posts[i].TotalVotes = pollTotalMap[id]
				if hasVotedMap[id] {
					opt := myPollVoteMap[id]
					posts[i].VotedOption = &opt
				}
			}
		}
	}
}

// GetForumPostByID returns one post with the caller's vote/save/poll state so
// a notification deep link can render it exactly like a feed card.
func (s *Service) GetForumPostByID(postID uint, currentUserID uint) (*PostResponse, error) {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return nil, errors.New("post not found")
	}

	if currentUserID != 0 {
		if vote, err := s.repo.FindVote(postID, currentUserID); err == nil {
			post.IsLiked = vote.Vote == 1
			post.IsDisliked = vote.Vote == -1
		}
		if _, err := s.repo.FindSave(postID, currentUserID); err == nil {
			post.IsSaved = true
		}
	}

	if post.IsPoll {
		if allVotes, err := s.repo.GetAllPollVotesByPostID(postID); err == nil {
			results := make(map[int]int)
			total := 0
			for _, v := range allVotes {
				results[v.OptionIdx]++
				total++
			}
			post.PollResults = results
			post.TotalVotes = total
		}
		if currentUserID != 0 {
			if v, err := s.repo.GetPollVoteByPostAndUser(postID, currentUserID); err == nil {
				opt := v.OptionIdx
				post.VotedOption = &opt
			}
		}
	}

	s.setSinglePostMemberStatus(post, currentUserID)

	resp := mapPostToResponse(*post)
	return &resp, nil
}

func (s *Service) GetTrendingForumPosts() ([]TrendingPostResponse, error) {
	posts, err := s.repo.GetTrendingPosts(5)
	if err != nil {
		return nil, errors.New("failed to fetch trending posts")
	}

	var responses []TrendingPostResponse
	for _, p := range posts {
		responses = append(responses, TrendingPostResponse{
			ID:           p.ID,
			Title:        p.Title,
			Category:     p.Category,
			Upvotes:      p.Upvotes,
			CommentCount: p.CommentCount,
		})
	}

	return responses, nil
}

func (s *Service) GetForumPostComments(postID uint, limit, offset int, sort string) (map[string]interface{}, error) {
	totalCount, err := s.repo.GetCommentCount(postID)
	if err != nil {
		return nil, errors.New("failed to fetch comments")
	}

	topComments, err := s.repo.GetTopComments(postID, limit, offset, sort)
	if err != nil {
		return nil, errors.New("failed to fetch comments")
	}

	parentIDs := make([]uint, len(topComments))
	for i, c := range topComments {
		parentIDs[i] = c.ID
	}
	replyCounts, _ := s.repo.GetReplyCountsByParentIDs(parentIDs)

	for i := range topComments {
		topComments[i].ReplyCount = replyCounts[topComments[i].ID]
	}

	var commentResponses []CommentResponse
	for _, c := range topComments {
		commentResponses = append(commentResponses, mapCommentToResponse(c))
	}

	return map[string]interface{}{
		"comments":    commentResponses,
		"total_count": totalCount,
	}, nil
}

func (s *Service) GetRepliesByParentID(parentID uint) ([]CommentResponse, error) {
	replies, err := s.repo.GetRepliesByParentID(parentID)
	if err != nil {
		return nil, errors.New("failed to fetch replies")
	}

	replyIDs := make([]uint, len(replies))
	for i, r := range replies {
		replyIDs[i] = r.ID
	}
	replyCounts, _ := s.repo.GetReplyCountsByParentIDs(replyIDs)
	for i := range replies {
		replies[i].ReplyCount = replyCounts[replies[i].ID]
	}

	var responses []CommentResponse
	for _, r := range replies {
		responses = append(responses, mapCommentToResponse(r))
	}
	parentNames, _ := s.repo.GetParentUserNames([]uint{parentID})
	for i := range responses {
		if parentNames != nil {
			responses[i].ParentUserName = parentNames[parentID]
		}
	}
	return responses, nil
}

func (s *Service) CreateForumPost(req CreatePostRequest, userID uint) (*PostResponse, error) {
	if req.CommunityID == 0 {
		general, err := s.repo.FindCommunityByName("General")
		if err != nil {
			return nil, errors.New("General community not found")
		}
		req.CommunityID = general.ID
	}

	community, err := s.repo.GetCommunityByID(req.CommunityID)
	if err != nil {
		return nil, errors.New("community not found")
	}
	if !community.IsGeneral {
		_, err = s.repo.FindMembership(req.CommunityID, userID)
		if err != nil {
			return nil, errors.New("you must join this community before posting")
		}
	}

	postType, err := normalizePostType(req.PostType)
	if err != nil {
		return nil, err
	}
	tags, err := normalizeTags(req.Tags)
	if err != nil {
		return nil, err
	}

	poll, err := normalizePoll(req.PollOptions)
	if err != nil {
		return nil, err
	}
	if req.IsPoll && len(poll) == 0 {
		return nil, errPollOptions
	}
	pollOptionsJSON, _ := json.Marshal(poll)

	post := &ForumPost{
		PostType:    postType,
		Tags:        tags,
		UserID:      userID,
		CommunityID: req.CommunityID,
		Category:    req.Category,
		Title:       req.Title,
		Content:     req.Content,
		ImageURL:    req.ImageURL,
		VideoURL:    req.VideoURL,
		PollOptions: string(pollOptionsJSON),
		IsPoll:      len(poll) > 0,
	}

	if err := s.repo.CreatePost(post); err != nil {
		return nil, errors.New("failed to create post")
	}

	post, err = s.repo.GetPostByID(post.ID)
	if err != nil {
		return nil, errors.New("failed to fetch created post")
	}

	s.setSinglePostMemberStatus(post, userID)
	resp := mapPostToResponse(*post)
	return &resp, nil
}

func (s *Service) UpdateForumPost(postID uint, userID uint, req UpdatePostRequest) (*PostResponse, error) {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return nil, errors.New("post not found")
	}

	if post.UserID != userID {
		return nil, errors.New("you can only edit your own posts")
	}

	if req.Title != nil {
		post.Title = *req.Title
	}
	if req.Content != nil {
		post.Content = *req.Content
	}
	if req.PostType != nil {
		postType, err := normalizePostType(*req.PostType)
		if err != nil {
			return nil, err
		}
		post.PostType = postType
	}
	if req.Tags != nil {
		tags, err := normalizeTags(*req.Tags)
		if err != nil {
			return nil, err
		}
		post.Tags = tags
	}

	if err := s.repo.UpdatePost(post); err != nil {
		return nil, errors.New("failed to update post")
	}

	post, err = s.repo.GetPostByID(post.ID)
	if err != nil {
		return nil, errors.New("failed to fetch updated post")
	}

	resp := mapPostToResponse(*post)
	return &resp, nil
}

func (s *Service) DeleteForumPost(postID uint, userID uint) error {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return errors.New("post not found")
	}

	if post.UserID != userID {
		return errors.New("you can only delete your own posts")
	}

	s.repo.DeleteCommentsByPostID(post.ID)
	s.repo.DeleteVotesByPostID(post.ID)
	s.repo.DeleteSavesByPostID(post.ID)
	s.repo.DeletePollVotesByPostID(post.ID)
	s.repo.DeleteReportsByPostID(post.ID)
	s.repo.DeleteNotInterestedByPostID(post.ID)

	if err := s.repo.DeletePost(post); err != nil {
		return errors.New("failed to delete post")
	}
	s.deletePostFiles(*post)

	return nil
}

func (s *Service) AdminDeleteForumPost(postID uint) error {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return errors.New("post not found")
	}

	s.repo.DeleteCommentsByPostID(post.ID)
	s.repo.DeleteVotesByPostID(post.ID)
	s.repo.DeleteSavesByPostID(post.ID)
	s.repo.DeletePollVotesByPostID(post.ID)
	s.repo.DeleteReportsByPostID(post.ID)
	s.repo.DeleteNotInterestedByPostID(post.ID)

	if err := s.repo.HardDeletePost(post.ID); err != nil {
		return errors.New("failed to delete post")
	}
	s.deletePostFiles(*post)

	_ = s.notifier.Notify(context.Background(), notification.NotifyRequest{
		EventKey:   notification.EventSocialForumModerated,
		Recipients: []notification.Ref{{Type: "user", ID: post.UserID}},
	})

	return nil
}

func (s *Service) LikeForumPost(postID uint, userID uint) (*PostResponse, error) {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return nil, errors.New("post not found")
	}

	existingVote, err := s.repo.FindVote(postID, userID)
	likeAdded := false

	if err == nil {
		if existingVote.Vote == 1 {
			s.repo.DeleteVote(existingVote)
			if post.Upvotes > 0 {
				post.Upvotes--
			}
			post.IsLiked = false
		} else {
			existingVote.Vote = 1
			s.repo.UpdateVote(existingVote)
			post.Upvotes++
			if post.Downvotes > 0 {
				post.Downvotes--
			}
			post.IsLiked = true
			post.IsDisliked = false
			likeAdded = true
		}
	} else {
		vote := &ForumVote{
			PostID: postID,
			UserID: userID,
			Vote:   1,
		}
		s.repo.CreateVote(vote)
		post.Upvotes++
		post.IsLiked = true
		likeAdded = true
	}

	s.repo.UpdatePostVotes(postID, post.Upvotes, post.Downvotes)

	if likeAdded && post.UserID != userID {
		s.notifyPostLike(post, userID)
	}

	resp := mapPostToResponse(*post)
	return &resp, nil
}

// notifyPostLike emits one grouped "liked your post" notification. The
// notification service merges likes for the same post into a single inbox row
// so the recipient sees "A, B and N more liked your post."
func (s *Service) notifyPostLike(post *ForumPost, likerID uint) {
	name := ""
	if liker, err := s.repo.GetUserByID(likerID); err == nil {
		name = strings.TrimSpace(liker.FirstName + " " + liker.LastName)
	}
	if name == "" {
		name = "Someone"
	}
	_ = s.notifier.Notify(context.Background(), notification.NotifyRequest{
		EventKey:     notification.EventSocialForumLike,
		Recipients:   []notification.Ref{{Type: "user", ID: post.UserID}},
		AggregateKey: fmt.Sprintf("forum_like:%d", post.ID),
		Data: map[string]any{
			"name":         name,
			"summary":      name, // re-rendered by the notification service as likes accumulate
			"post_id":      post.ID,
			"community_id": post.CommunityID,
		},
	})
}

func (s *Service) DislikeForumPost(postID uint, userID uint) (*PostResponse, error) {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return nil, errors.New("post not found")
	}

	existingVote, err := s.repo.FindVote(postID, userID)

	if err == nil {
		if existingVote.Vote == -1 {
			s.repo.DeleteVote(existingVote)
			if post.Downvotes > 0 {
				post.Downvotes--
			}
			post.IsDisliked = false
		} else {
			existingVote.Vote = -1
			s.repo.UpdateVote(existingVote)
			post.Downvotes++
			if post.Upvotes > 0 {
				post.Upvotes--
			}
			post.IsLiked = false
			post.IsDisliked = true
		}
	} else {
		vote := &ForumVote{
			PostID: postID,
			UserID: userID,
			Vote:   -1,
		}
		s.repo.CreateVote(vote)
		post.Downvotes++
		post.IsDisliked = true
	}

	s.repo.UpdatePostVotes(postID, post.Upvotes, post.Downvotes)

	resp := mapPostToResponse(*post)
	return &resp, nil
}

func (s *Service) SaveForumPost(postID uint, userID uint) (*PostResponse, error) {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return nil, errors.New("post not found")
	}

	_, err = s.repo.FindSave(postID, userID)

	if err == nil {
		existingSave, _ := s.repo.FindSave(postID, userID)
		s.repo.DeleteSave(existingSave)
		post.IsSaved = false
	} else {
		save := &ForumSave{
			PostID: postID,
			UserID: userID,
		}
		s.repo.CreateSave(save)
		post.IsSaved = true
	}

	resp := mapPostToResponse(*post)
	return &resp, nil
}

func (s *Service) CreateForumComment(postID uint, userID uint, req CreateCommentRequest) (*CommentResponse, error) {
	comment := &ForumComment{
		PostID:   postID,
		UserID:   userID,
		Content:  req.Content,
		ImageURL: req.ImageURL,
		ParentID: req.ParentID,
	}

	if err := s.repo.CreateComment(comment); err != nil {
		return nil, errors.New("failed to create comment")
	}

	s.repo.IncrementCommentCount(postID)

	comment, err := s.repo.GetCommentByID(comment.ID)
	if err != nil {
		return nil, errors.New("failed to fetch created comment")
	}

	// Notify the post author (top-level comment) or the parent-comment author
	// (reply). A self-comment or self-reply never notifies.
	recipientID := uint(0)
	target := "post"
	if req.ParentID != nil {
		target = "comment"
		if parent, err := s.repo.GetCommentByID(*req.ParentID); err == nil {
			recipientID = parent.UserID
		}
	} else if post, err := s.repo.GetPostByID(postID); err == nil {
		recipientID = post.UserID
	}
	if recipientID != 0 && recipientID != userID {
		replyName := strings.TrimSpace(comment.User.FirstName + " " + comment.User.LastName)
		if replyName == "" {
			replyName = "Someone"
		}
		_ = s.notifier.Notify(context.Background(), notification.NotifyRequest{
			EventKey:   notification.EventSocialForumReply,
			Recipients: []notification.Ref{{Type: "user", ID: recipientID}},
			Data: map[string]any{
				"name":    replyName,
				"post_id": postID,
				"target":  target,
			},
		})
	}

	resp := mapCommentToResponse(*comment)
	return &resp, nil
}

func (s *Service) VoteForumPoll(postID uint, userID uint, optionIdx int) (*PostResponse, error) {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return nil, errors.New("post not found")
	}

	if !post.IsPoll {
		return nil, errors.New("post is not a poll")
	}

	existingVote, err := s.repo.GetPollVoteByPostAndUser(postID, userID)
	if err == nil {
		if existingVote.OptionIdx == optionIdx {
			s.repo.DeletePollVote(postID, userID)
			post.VotedOption = nil
		} else {
			existingVote.OptionIdx = optionIdx
			s.repo.UpdatePollVote(existingVote)
			post.VotedOption = &optionIdx
		}
	} else {
		vote := &ForumPollVote{
			PostID:    postID,
			UserID:    userID,
			OptionIdx: optionIdx,
		}
		s.repo.CreatePollVote(vote)
		post.VotedOption = &optionIdx
	}

	allPollVotes, _ := s.repo.GetAllPollVotesByPostID(postID)

	results := make(map[int]int)
	total := 0
	for _, v := range allPollVotes {
		results[v.OptionIdx]++
		total++
	}

	post.PollResults = results
	post.TotalVotes = total

	resp := mapPostToResponse(*post)
	return &resp, nil
}

func (s *Service) UploadForumMedia(files []*multipart.FileHeader) ([]string, error) {
	if len(files) == 0 {
		return nil, errors.New("no files provided")
	}

	var urls []string
	for _, file := range files {
		ct := file.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "video/") {
			continue
		}

		url, err := utils.SaveUploadedMedia(file, "forum")
		if err != nil {
			return nil, fmt.Errorf("failed to save file: %s", file.Filename)
		}

		urls = append(urls, url)
	}

	if len(urls) == 0 {
		return nil, errors.New("no valid image/video files were uploaded")
	}

	return urls, nil
}

func (s *Service) setSinglePostMemberStatus(post *ForumPost, userID uint) {
	if userID == 0 || post == nil || post.Community.ID == 0 {
		return
	}
	memberships, _ := s.repo.GetMembershipsByUserID(userID)
	for _, m := range memberships {
		if m.CommunityID == post.CommunityID {
			post.Community.IsMember = true
			return
		}
	}
}

func (s *Service) setCommunityMemberStatus(posts []ForumPost, userID uint) {
	if userID == 0 || len(posts) == 0 {
		return
	}
	memberships, _ := s.repo.GetMembershipsByUserID(userID)
	memberSet := make(map[uint]bool, len(memberships))
	for _, m := range memberships {
		memberSet[m.CommunityID] = true
	}
	for i := range posts {
		if posts[i].Community.ID != 0 {
			posts[i].Community.IsMember = memberSet[posts[i].CommunityID]
		}
	}
}

func mapPostToResponse(post ForumPost) PostResponse {
	resp := PostResponse{
		ID:                post.ID,
		CreatedAt:         post.CreatedAt.Format(time.RFC3339),
		UpdatedAt:         post.UpdatedAt.Format(time.RFC3339),
		UserID:            post.UserID,
		CommunityID:       post.CommunityID,
		Category:          post.Category,
		PostType:          post.PostType,
		Tags:              append([]string{}, post.Tags...),
		Title:             post.Title,
		Content:           post.Content,
		ImageURL:          post.ImageURL,
		VideoURL:          post.VideoURL,
		Upvotes:           post.Upvotes,
		Downvotes:         post.Downvotes,
		CommentCount:      post.CommentCount,
		AcceptedCommentID: post.AcceptedCommentID,
		IsPoll:            post.IsPoll,
		PollOptions:       post.PollOptions,
		IsLiked:           post.IsLiked,
		IsDisliked:        post.IsDisliked,
		IsSaved:           post.IsSaved,
		VotedOption:       post.VotedOption,
		PollResults:       post.PollResults,
		TotalVotes:        post.TotalVotes,
	}

	if post.User.ID != 0 {
		resp.UserName = post.User.FirstName + " " + post.User.LastName
		resp.User = &AuthorInfo{
			ID:        post.User.ID,
			FirstName: post.User.FirstName,
			LastName:  post.User.LastName,
			ImageURL:  post.User.ImageURL,
		}
	}

	if post.Community.ID != 0 {
		resp.Community = &CommunityResponse{
			ID:          post.Community.ID,
			Name:        post.Community.Name,
			Icon:        post.Community.Icon,
			BgColor:     post.Community.BgColor,
			IsGeneral:   post.Community.IsGeneral,
			MemberCount: post.Community.MemberCount,
			IsMember:    post.Community.IsMember,
		}
	}

	return resp
}

func mapCommentToResponse(comment ForumComment) CommentResponse {
	resp := CommentResponse{
		ID:         comment.ID,
		CreatedAt:  comment.CreatedAt.Format(time.RFC3339),
		PostID:     comment.PostID,
		UserID:     comment.UserID,
		Content:    comment.Content,
		ImageURL:   comment.ImageURL,
		ParentID:   comment.ParentID,
		ReplyCount: comment.ReplyCount,
	}

	if comment.User.ID != 0 {
		resp.User = CommentUser{
			ID:        comment.User.ID,
			FirstName: comment.User.FirstName,
			LastName:  comment.User.LastName,
			ImageURL:  comment.User.ImageURL,
		}
		resp.UserName = comment.User.FirstName + " " + comment.User.LastName
	}

	for _, r := range comment.Replies {
		resp.Replies = append(resp.Replies, mapCommentToResponse(r))
	}

	return resp
}

func (s *Service) ReportPost(postID, userID uint, req ReportPostRequest) error {
	if _, err := s.repo.GetPostByID(postID); err != nil {
		return errors.New("post not found")
	}
	report := &ForumReport{
		PostID:    postID,
		UserID:    userID,
		Reasons:   strings.Join(req.Reasons, ","),
		OtherText: req.OtherText,
	}
	if err := s.repo.CreateReport(report); err != nil {
		return err
	}

	audience, _ := s.notifier.ForRoles(context.Background(), "superadmin", "admin")
	if len(audience) > 0 {
		reason := strings.Join(req.Reasons, ", ")
		if req.OtherText != "" {
			if reason != "" {
				reason += "; "
			}
			reason += req.OtherText
		}
		_ = s.notifier.Notify(context.Background(), notification.NotifyRequest{
			EventKey:   notification.EventModerationForumReport,
			Recipients: audience,
			Data:       map[string]any{"kind": "post", "id": postID, "reason": reason},
		})
	}

	return nil
}

func (s *Service) NotInterested(postID, userID uint) error {
	if _, err := s.repo.GetPostByID(postID); err != nil {
		return errors.New("post not found")
	}
	ni := &ForumNotInterested{
		PostID: postID,
		UserID: userID,
	}
	return s.repo.CreateNotInterested(ni)
}

func (s *Service) GetAdminForumReports() ([]AdminForumReportResponse, error) {
	reports, err := s.repo.GetAllReports()
	if err != nil {
		return nil, errors.New("failed to fetch forum reports")
	}

	responses := make([]AdminForumReportResponse, 0, len(reports))
	for _, report := range reports {
		reasons := make([]string, 0)
		for _, reason := range strings.Split(report.Reasons, ",") {
			if trimmed := strings.TrimSpace(reason); trimmed != "" {
				reasons = append(reasons, trimmed)
			}
		}
		responses = append(responses, AdminForumReportResponse{
			ID:        report.ID,
			CreatedAt: report.CreatedAt.Format(time.RFC3339),
			PostID:    report.PostID,
			Post:      mapPostToResponse(report.Post),
			UserID:    report.UserID,
			Reporter: UserInfo{
				ID:        report.User.ID,
				FirstName: report.User.FirstName,
				LastName:  report.User.LastName,
				Email:     report.User.Email,
				ImageURL:  report.User.ImageURL,
			},
			Reasons:   reasons,
			OtherText: report.OtherText,
		})
	}
	return responses, nil
}

func (s *Service) GetAdminPostComments(postID uint) ([]CommentResponse, error) {
	if _, err := s.repo.GetPostByID(postID); err != nil {
		return nil, errors.New("post not found")
	}
	comments, err := s.repo.GetAllCommentsByPostID(postID)
	if err != nil {
		return nil, errors.New("failed to fetch comments")
	}
	return buildCommentTree(comments), nil
}

func (s *Service) AdminDeleteForumComment(commentID uint) (int64, error) {
	comment, err := s.repo.GetCommentByID(commentID)
	if err != nil {
		return 0, errors.New("comment not found")
	}
	_, deleted, err := s.repo.DeleteCommentTree(commentID)
	if err != nil {
		return 0, errors.New("comment not found")
	}
	_ = s.notifier.Notify(context.Background(), notification.NotifyRequest{
		EventKey:   notification.EventSocialForumModerated,
		Recipients: []notification.Ref{{Type: "user", ID: comment.UserID}},
	})
	return deleted, nil
}

func buildCommentTree(comments []ForumComment) []CommentResponse {
	children := make(map[uint][]ForumComment)
	roots := make([]ForumComment, 0)
	byID := make(map[uint]ForumComment, len(comments))
	for _, comment := range comments {
		byID[comment.ID] = comment
		if comment.ParentID == nil {
			roots = append(roots, comment)
		} else {
			children[*comment.ParentID] = append(children[*comment.ParentID], comment)
		}
	}

	var build func(ForumComment) CommentResponse
	build = func(comment ForumComment) CommentResponse {
		response := mapCommentToResponse(comment)
		if comment.ParentID != nil {
			if parent, ok := byID[*comment.ParentID]; ok {
				response.ParentUserName = strings.TrimSpace(parent.User.FirstName + " " + parent.User.LastName)
			}
		}
		for _, child := range children[comment.ID] {
			response.Replies = append(response.Replies, build(child))
		}
		response.ReplyCount = len(response.Replies)
		return response
	}

	responses := make([]CommentResponse, 0, len(roots))
	for _, root := range roots {
		responses = append(responses, build(root))
	}
	return responses
}

func (s *Service) GetNotInterestedPostIDs(userID uint) ([]uint, error) {
	return s.repo.GetNotInterestedPostIDs(userID)
}

func ParseUint(s string) (uint, error) {
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, err
	}
	return uint(v), nil
}

// AnswerAwarder pays the author of an accepted answer.
type AnswerAwarder interface {
	AnswerAccepted(ctx context.Context, userID, postID uint) error
}

func (s *Service) WithAnswerAwarder(a AnswerAwarder) *Service {
	s.answerAwarder = a
	return s
}

// AcceptAnswer lets the post's author mark someone else's comment as the answer.
func (s *Service) AcceptAnswer(postID, commentID, userID uint) error {
	post, err := s.repo.GetPostByID(postID)
	if err != nil {
		return ErrAnswerNotFound
	}
	if post.UserID != userID {
		return ErrNotPostAuthor
	}
	comment, err := s.repo.GetCommentByID(commentID)
	if err != nil || comment.PostID != postID || comment.UserID == userID {
		return ErrAnswerNotFound
	}
	if err := s.repo.SetAcceptedComment(postID, commentID); err != nil {
		return err
	}
	if s.answerAwarder != nil {
		if err := s.answerAwarder.AnswerAccepted(context.Background(), comment.UserID, postID); err != nil {
			log.Printf("forum: could not award coins: %v", err)
		}
	}
	return nil
}

var (
	ErrAnswerNotFound = errors.New("answer not found")
	ErrNotPostAuthor  = errors.New("only the person who asked can accept an answer")
)
