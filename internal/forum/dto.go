package forum

type CreateCommunityRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	BgColor     string `json:"bg_color"`
}

type UpdateCommunityRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	BgColor     string `json:"bg_color"`
}

type CreatePostRequest struct {
	CommunityID uint     `json:"community_id"`
	Category    string   `json:"category"`
	Title       string   `json:"title" binding:"required"`
	Content     string   `json:"content"`
	ImageURL    string   `json:"image_url"`
	VideoURL    string   `json:"video_url"`
	PollOptions []string `json:"poll_options"`
	IsPoll      bool     `json:"is_poll"`
	PostType    string   `json:"post_type"`
	Tags        []string `json:"tags"`
}

type UpdatePostRequest struct {
	Title    *string   `json:"title"`
	Content  *string   `json:"content"`
	PostType *string   `json:"post_type"`
	Tags     *[]string `json:"tags"`
}

type CreateCommentRequest struct {
	Content  string `json:"content" binding:"required"`
	ImageURL string `json:"image_url"`
	ParentID *uint  `json:"parent_id"`
}

type VotePollRequest struct {
	OptionIdx *int `json:"option_index" binding:"required"`
}

type ReportPostRequest struct {
	Reasons   []string `json:"reasons" binding:"required"`
	OtherText string   `json:"other_text"`
}

type CommunityResponse struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	BgColor     string `json:"bg_color"`
	MemberCount int    `json:"member_count"`
	IsMember    bool   `json:"is_member"`
	IsGeneral   bool   `json:"is_general"`
	PostCount   int    `json:"post_count"`
}

type PostResponse struct {
	ID                uint               `json:"id"`
	CreatedAt         string             `json:"created_at"`
	UpdatedAt         string             `json:"updated_at"`
	UserID            uint               `json:"user_id"`
	User              *AuthorInfo        `json:"user"`
	UserName          string             `json:"user_name"`
	CommunityID       uint               `json:"community_id"`
	Community         *CommunityResponse `json:"community"`
	Category          string             `json:"category"`
	PostType          string             `json:"post_type"`
	Tags              []string           `json:"tags"`
	CoinsAwarded      int64              `json:"coins_awarded,omitempty"`
	AcceptedCommentID *uint              `json:"accepted_comment_id"`
	Title             string             `json:"title"`
	Content           string             `json:"content"`
	ImageURL          string             `json:"image_url"`
	VideoURL          string             `json:"video_url"`
	Upvotes           int                `json:"upvotes"`
	Downvotes         int                `json:"downvotes"`
	CommentCount      int                `json:"comment_count"`
	IsPoll            bool               `json:"is_poll"`
	PollOptions       string             `json:"poll_options"`
	IsLiked           bool               `json:"is_liked"`
	IsDisliked        bool               `json:"is_disliked"`
	IsSaved           bool               `json:"is_saved"`
	VotedOption       *int               `json:"voted_option"`
	PollResults       map[int]int        `json:"poll_results"`
	TotalVotes        int                `json:"total_votes"`
}

type CommentUser struct {
	ID        uint   `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	ImageURL  string `json:"image_url"`
}

type CommentResponse struct {
	ID             uint              `json:"id"`
	CreatedAt      string            `json:"created_at"`
	PostID         uint              `json:"post_id"`
	UserID         uint              `json:"user_id"`
	User           CommentUser       `json:"user"`
	UserName       string            `json:"user_name"`
	Content        string            `json:"content"`
	ImageURL       string            `json:"image_url"`
	ParentID       *uint             `json:"parent_id"`
	ParentUserName string            `json:"parent_user_name"`
	ReplyCount     int               `json:"reply_count"`
	Replies        []CommentResponse `json:"replies"`
}

type TrendingPostResponse struct {
	ID           uint   `json:"id"`
	Title        string `json:"title"`
	Category     string `json:"category"`
	Upvotes      int    `json:"upvotes"`
	CommentCount int    `json:"comment_count"`
}

type AdminForumReportResponse struct {
	ID        uint         `json:"id"`
	CreatedAt string       `json:"created_at"`
	PostID    uint         `json:"post_id"`
	Post      PostResponse `json:"post"`
	UserID    uint         `json:"user_id"`
	Reporter  UserInfo     `json:"reporter"`
	Reasons   []string     `json:"reasons"`
	OtherText string       `json:"other_text"`
}

// AuthorInfo is a post's author as shown to anyone, including logged-out
// visitors. It deliberately has no email field; UserInfo is for admin responses.
type AuthorInfo struct {
	ID        uint   `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	ImageURL  string `json:"image_url"`
}

type UserInfo struct {
	ID        uint   `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Email     string `json:"email"`
	ImageURL  string `json:"image_url"`
}
