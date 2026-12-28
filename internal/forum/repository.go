package forum

import (
	"time"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) GetAllCommunities() ([]ForumCommunity, error) {
	var communities []ForumCommunity
	err := r.db.Find(&communities).Error
	return communities, err
}

func (r *Repository) GetCommunityByID(id uint) (*ForumCommunity, error) {
	var community ForumCommunity
	err := r.db.First(&community, id).Error
	return &community, err
}

func (r *Repository) GetMemberCount(communityID uint) (int64, error) {
	var count int64
	err := r.db.Model(&ForumCommunityMember{}).Where("community_id = ?", communityID).Count(&count).Error
	return count, err
}

func (r *Repository) GetPostCount(communityID uint) (int64, error) {
	var count int64
	err := r.db.Model(&ForumPost{}).Where("community_id = ?", communityID).Count(&count).Error
	return count, err
}

func (r *Repository) GetMembershipsByUserID(userID uint) ([]ForumCommunityMember, error) {
	var memberships []ForumCommunityMember
	err := r.db.Where("user_id = ?", userID).Find(&memberships).Error
	return memberships, err
}

func (r *Repository) FindMembership(communityID, userID uint) (*ForumCommunityMember, error) {
	var member ForumCommunityMember
	err := r.db.Where("community_id = ? AND user_id = ?", communityID, userID).First(&member).Error
	return &member, err
}

func (r *Repository) CreateMembership(member *ForumCommunityMember) error {
	return r.db.Create(member).Error
}

func (r *Repository) DeleteMembership(member *ForumCommunityMember) error {
	return r.db.Delete(member).Error
}

func (r *Repository) CreateCommunity(community *ForumCommunity) error {
	return r.db.Create(community).Error
}

func (r *Repository) GetAllPosts(category, communityID, tag string, currentUserID uint, limit, offset int) ([]ForumPost, int64, error) {
	var posts []ForumPost
	var total int64
	query := r.db.Preload("User").Preload("Community")

	if communityID != "" {
		query = query.Where("community_id = ?", communityID)
	} else if category == "Feed" && currentUserID != 0 {
		memberships, err := r.GetMembershipsByUserID(currentUserID)
		if err == nil && len(memberships) > 0 {
			communityIDs := make([]uint, 0, len(memberships)+1)
			for _, m := range memberships {
				communityIDs = append(communityIDs, m.CommunityID)
			}
			var general ForumCommunity
			if err := r.db.Where("is_general = ?", true).First(&general).Error; err == nil {
				already := false
				for _, id := range communityIDs {
					if id == general.ID {
						already = true
						break
					}
				}
				if !already {
					communityIDs = append(communityIDs, general.ID)
				}
			}
			query = query.Where("community_id IN ?", communityIDs)
		}
	}

	if category == "Saved" {
		query = query.Joins("JOIN forum_saves ON forum_saves.post_id = forum_posts.id").
			Where("forum_saves.user_id = ?", currentUserID)
	} else if category != "" && category != "Home Feed" && category != "Latest" && category != "Trending" && category != "Feed" {
		query = query.Where("category = ?", category)
	}

	if tag != "" {
		// Tags are stored as a JSON array of normalised strings, so quoting the
		// tag matches it exactly ("neb" never matches "nebula").
		query = query.Where(`tags LIKE ? ESCAPE '\'`, `%"`+likeEscaper.Replace(tag)+`"%`)
	}

	countQuery := query.Session(&gorm.Session{})
	countQuery.Model(&ForumPost{}).Count(&total)

	if category == "Trending" {
		query = query.Order("upvotes DESC, created_at DESC")
	} else {
		query = query.Order("created_at DESC")
	}

	err := query.Limit(limit).Offset(offset).Find(&posts).Error
	return posts, total, err
}

func (r *Repository) GetUserByID(id uint) (*User, error) {
	var user User
	if err := r.db.Table("users").First(&user, id).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) GetPostByID(id uint) (*ForumPost, error) {
	var post ForumPost
	err := r.db.Preload("User").Preload("Community").First(&post, id).Error
	return &post, err
}

func (r *Repository) CreatePost(post *ForumPost) error {
	return r.db.Create(post).Error
}

func (r *Repository) UpdatePost(post *ForumPost) error {
	return r.db.Save(post).Error
}

func (r *Repository) DeletePost(post *ForumPost) error {
	return r.db.Delete(post).Error
}

func (r *Repository) UpdatePostVotes(postID uint, upvotes, downvotes int) error {
	return r.db.Model(&ForumPost{}).Where("id = ?", postID).Updates(map[string]interface{}{
		"upvotes":   upvotes,
		"downvotes": downvotes,
	}).Error
}

func (r *Repository) FindVote(postID, userID uint) (*ForumVote, error) {
	var vote ForumVote
	err := r.db.Where("post_id = ? AND user_id = ?", postID, userID).First(&vote).Error
	return &vote, err
}

func (r *Repository) CreateVote(vote *ForumVote) error {
	return r.db.Create(vote).Error
}

func (r *Repository) UpdateVote(vote *ForumVote) error {
	return r.db.Save(vote).Error
}

func (r *Repository) DeleteVote(vote *ForumVote) error {
	return r.db.Delete(vote).Error
}

func (r *Repository) FindSave(postID, userID uint) (*ForumSave, error) {
	var save ForumSave
	err := r.db.Where("post_id = ? AND user_id = ?", postID, userID).First(&save).Error
	return &save, err
}

func (r *Repository) CreateSave(save *ForumSave) error {
	return r.db.Create(save).Error
}

func (r *Repository) DeleteSave(save *ForumSave) error {
	return r.db.Delete(save).Error
}

func (r *Repository) GetVotesByUserID(userID uint) ([]ForumVote, error) {
	var votes []ForumVote
	err := r.db.Where("user_id = ?", userID).Find(&votes).Error
	return votes, err
}

func (r *Repository) GetSavesByUserID(userID uint) ([]ForumSave, error) {
	var saves []ForumSave
	err := r.db.Where("user_id = ?", userID).Find(&saves).Error
	return saves, err
}

func (r *Repository) GetPollVotesByPostIDs(postIDs []uint) ([]ForumPollVote, error) {
	var votes []ForumPollVote
	err := r.db.Where("post_id IN ?", postIDs).Find(&votes).Error
	return votes, err
}

func (r *Repository) GetPollVoteByPostAndUser(postID, userID uint) (*ForumPollVote, error) {
	var vote ForumPollVote
	err := r.db.Where("post_id = ? AND user_id = ?", postID, userID).First(&vote).Error
	return &vote, err
}

func (r *Repository) CreatePollVote(vote *ForumPollVote) error {
	return r.db.Create(vote).Error
}

func (r *Repository) DeletePollVote(postID, userID uint) error {
	return r.db.Where("post_id = ? AND user_id = ?", postID, userID).Delete(&ForumPollVote{}).Error
}

func (r *Repository) UpdatePollVote(vote *ForumPollVote) error {
	return r.db.Save(vote).Error
}

func (r *Repository) GetAllPollVotesByPostID(postID uint) ([]ForumPollVote, error) {
	var votes []ForumPollVote
	err := r.db.Where("post_id = ?", postID).Find(&votes).Error
	return votes, err
}

func (r *Repository) GetTopComments(postID uint, limit, offset int, sort string) ([]ForumComment, error) {
	var comments []ForumComment
	orderClause := "created_at DESC"
	if sort == "popular" {
		orderClause = "reply_count DESC, created_at DESC"
	}
	err := r.db.Preload("User").
		Where("post_id = ? AND parent_id IS NULL", postID).
		Limit(limit).
		Offset(offset).
		Order(orderClause).
		Find(&comments).Error
	return comments, err
}

func (r *Repository) GetCommentCount(postID uint) (int64, error) {
	var count int64
	err := r.db.Model(&ForumComment{}).Where("post_id = ? AND parent_id IS NULL", postID).Count(&count).Error
	return count, err
}

func (r *Repository) GetReplyCountsByParentIDs(parentIDs []uint) (map[uint]int, error) {
	result := make(map[uint]int)
	if len(parentIDs) == 0 {
		return result, nil
	}
	type row struct {
		ParentID uint
		Cnt      int
	}
	var rows []row
	err := r.db.Model(&ForumComment{}).
		Select("parent_id, COUNT(*) as cnt").
		Where("parent_id IN ?", parentIDs).
		Group("parent_id").
		Scan(&rows).Error
	if err != nil {
		return result, err
	}
	for _, r := range rows {
		result[r.ParentID] = r.Cnt
	}
	return result, nil
}

func (r *Repository) GetRepliesByParentID(parentID uint) ([]ForumComment, error) {
	var replies []ForumComment
	err := r.db.Preload("User").
		Where("parent_id = ?", parentID).
		Order("created_at ASC").
		Find(&replies).Error
	return replies, err
}

func (r *Repository) GetParentUserNames(parentIDs []uint) (map[uint]string, error) {
	if len(parentIDs) == 0 {
		return nil, nil
	}
	type row struct {
		CommentID uint
		UserName  string
	}
	var rows []row
	err := r.db.Table("forum_comments").
		Select("forum_comments.id as comment_id, users.first_name || ' ' || users.last_name as user_name").
		Joins("JOIN users ON users.id = forum_comments.user_id").
		Where("forum_comments.id IN ?", parentIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make(map[uint]string)
	for _, r := range rows {
		result[r.CommentID] = r.UserName
	}
	return result, nil
}

func (r *Repository) CreateComment(comment *ForumComment) error {
	return r.db.Create(comment).Error
}

func (r *Repository) GetCommentByID(id uint) (*ForumComment, error) {
	var comment ForumComment
	err := r.db.Preload("User").First(&comment, id).Error
	return &comment, err
}

func (r *Repository) GetAllCommentsByPostID(postID uint) ([]ForumComment, error) {
	var comments []ForumComment
	err := r.db.Preload("User").
		Where("post_id = ?", postID).
		Order("created_at ASC").
		Find(&comments).Error
	return comments, err
}

func (r *Repository) DeleteCommentTree(commentID uint) (uint, int64, error) {
	var postID uint
	var deleted int64

	err := r.db.Transaction(func(tx *gorm.DB) error {
		var root ForumComment
		if err := tx.First(&root, commentID).Error; err != nil {
			return err
		}
		postID = root.PostID

		ids := []uint{root.ID}
		frontier := []uint{root.ID}
		for len(frontier) > 0 {
			var children []uint
			if err := tx.Model(&ForumComment{}).
				Where("parent_id IN ?", frontier).
				Pluck("id", &children).Error; err != nil {
				return err
			}
			if len(children) == 0 {
				break
			}
			ids = append(ids, children...)
			frontier = children
		}

		result := tx.Where("id IN ?", ids).Delete(&ForumComment{})
		if result.Error != nil {
			return result.Error
		}
		deleted = result.RowsAffected

		return tx.Model(&ForumPost{}).
			Where("id = ?", postID).
			UpdateColumn("comment_count", gorm.Expr("CASE WHEN comment_count >= ? THEN comment_count - ? ELSE 0 END", deleted, deleted)).Error
	})

	return postID, deleted, err
}

func (r *Repository) IncrementCommentCount(postID uint) error {
	return r.db.Model(&ForumPost{}).Where("id = ?", postID).Update("comment_count", gorm.Expr("comment_count + 1")).Error
}

func (r *Repository) UpdateCommunity(community *ForumCommunity) error {
	return r.db.Save(community).Error
}

func (r *Repository) DeleteCommunity(community *ForumCommunity) error {
	return r.db.Delete(community).Error
}

func (r *Repository) FindCommunityByName(name string) (*ForumCommunity, error) {
	var community ForumCommunity
	err := r.db.Where("name = ?", name).First(&community).Error
	return &community, err
}

func (r *Repository) GetPostsByCommunityID(communityID uint) ([]ForumPost, error) {
	var posts []ForumPost
	err := r.db.Where("community_id = ?", communityID).Find(&posts).Error
	return posts, err
}

func (r *Repository) DeleteCommentsByPostID(postID uint) error {
	return r.db.Where("post_id = ?", postID).Delete(&ForumComment{}).Error
}

func (r *Repository) DeleteVotesByPostID(postID uint) error {
	return r.db.Where("post_id = ?", postID).Delete(&ForumVote{}).Error
}

func (r *Repository) DeleteSavesByPostID(postID uint) error {
	return r.db.Where("post_id = ?", postID).Delete(&ForumSave{}).Error
}

func (r *Repository) DeletePollVotesByPostID(postID uint) error {
	return r.db.Where("post_id = ?", postID).Delete(&ForumPollVote{}).Error
}

func (r *Repository) DeleteMembersByCommunityID(communityID uint) error {
	return r.db.Where("community_id = ?", communityID).Delete(&ForumCommunityMember{}).Error
}

func (r *Repository) HardDeletePost(postID uint) error {
	return r.db.Unscoped().Where("id = ?", postID).Delete(&ForumPost{}).Error
}

func (r *Repository) GetTrendingPosts(limit int) ([]ForumPost, error) {
	var posts []ForumPost
	err := r.db.Where("created_at >= ?", time.Now().Add(-24*time.Hour)).
		Order("(upvotes + comment_count) DESC").
		Limit(limit).
		Find(&posts).Error
	return posts, err
}

func (r *Repository) CreateReport(report *ForumReport) error {
	return r.db.Where("post_id = ? AND user_id = ?", report.PostID, report.UserID).
		Assign(map[string]any{"reasons": report.Reasons, "other_text": report.OtherText, "reviewed_at": nil}).
		FirstOrCreate(report).Error
}

func (r *Repository) CreateNotInterested(ni *ForumNotInterested) error {
	return r.db.Where("post_id = ? AND user_id = ?", ni.PostID, ni.UserID).FirstOrCreate(ni).Error
}

func (r *Repository) GetAllReports() ([]ForumReport, error) {
	var reports []ForumReport
	err := r.db.Joins("JOIN forum_posts ON forum_posts.id = forum_reports.post_id AND forum_posts.deleted_at IS NULL").
		Preload("Post.User").Preload("Post.Community").Preload("User").
		Order("forum_reports.created_at DESC").Find(&reports).Error
	return reports, err
}

func (r *Repository) DeleteReportsByPostID(postID uint) error {
	return r.db.Where("post_id = ?", postID).Delete(&ForumReport{}).Error
}

func (r *Repository) DeleteNotInterestedByPostID(postID uint) error {
	return r.db.Where("post_id = ?", postID).Delete(&ForumNotInterested{}).Error
}

func (r *Repository) GetNotInterestedPostIDs(userID uint) ([]uint, error) {
	var ids []uint
	err := r.db.Model(&ForumNotInterested{}).Where("user_id = ?", userID).Pluck("post_id", &ids).Error
	return ids, err
}

func (r *Repository) SetAcceptedComment(postID, commentID uint) error {
	return r.db.Model(&ForumPost{}).Where("id = ?", postID).Update("accepted_comment_id", commentID).Error
}
