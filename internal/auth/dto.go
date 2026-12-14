package auth

import (
	"encoding/json"
	"time"
)

type RegisterRequest struct {
	Email          string `json:"email" binding:"required,email"`
	Password       string `json:"password" binding:"required,min=6"`
	FirstName      string `json:"first_name" binding:"required"`
	LastName       string `json:"last_name" binding:"required"`
	Role           string `json:"role"`
	EducationLevel string `json:"education_level"`
	// ReferralCode is the code from the invite link, captured at /r/[code] and sent
	// by the client on registration.
	//
	// Deliberately WITHOUT a binding tag. An invite code is a field a student may
	// simply not have, and a `binding:"required"` or a length constraint here
	// would turn "arrived without an invite" into a 400 on the product's main
	// registration path. It is also never an error to send a wrong one: the code is
	// normalised and looked up, an unknown code simply attributes nothing, and
	// nothing tells the client whether the code existed — which is deliberate, so
	// that this endpoint is not an oracle for testing codes against.
	//
	// The whole field is a string the server stages and looks up. No amount, no
	// role, nothing that could change what the signup is worth.
	ReferralCode string `json:"referral_code"`
}

type LoginRequest struct {
	Email     string `json:"email" binding:"required,email"`
	Password  string `json:"password" binding:"required"`
	IPAddress string `json:"-"`
	UserAgent string `json:"-"`
}

type SendOTPRequest struct {
	Email string `json:"email" binding:"required,email"`
	Type  string `json:"type"` // "verification" (registration) or "password_reset" (forgot password)
}

type VerifyOTPRequest struct {
	Email string `json:"email" binding:"required,email"`
	OTP   string `json:"otp" binding:"required"`
}

type ResetPasswordRequest struct {
	Email    string `json:"email" binding:"required,email"`
	OTP      string `json:"otp" binding:"required"`
	Password string `json:"password" binding:"required,min=6"`
}

type SavePreferencesRequest struct {
	PreferenceRole string                 `json:"preference_role" binding:"required"`
	PreferenceFlow string                 `json:"preference_flow" binding:"required"`
	Preferences    map[string]interface{} `json:"preferences" binding:"required"`
}

type SaveInstitutionPreferencesRequest struct {
	Preferences map[string]interface{} `json:"preferences" binding:"required"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required,min=6"`
}

type EducationEntryRequest struct {
	Level           string `json:"level" binding:"required"`
	InstitutionName string `json:"institution_name" binding:"required"`
	BoardUniversity string `json:"board_university" binding:"required"`
	Country         string `json:"country" binding:"required"`
	Stream          string `json:"stream"`
	StartYear       string `json:"start_year" binding:"required"`
	EndYear         string `json:"end_year" binding:"required"`
	GradingSystem   string `json:"grading_system"`
	Grade           string `json:"grade"`
}

type EducationEntryResponse struct {
	ID              uint   `json:"id"`
	Level           string `json:"level"`
	InstitutionName string `json:"institution_name"`
	BoardUniversity string `json:"board_university"`
	Country         string `json:"country"`
	Stream          string `json:"stream"`
	StartYear       string `json:"start_year"`
	EndYear         string `json:"end_year"`
	GradingSystem   string `json:"grading_system"`
	Grade           string `json:"grade"`
}

type UpdateProfileRequest struct {
	FirstName      string `json:"first_name"`
	LastName       string `json:"last_name"`
	MiddleName     string `json:"middle_name"`
	Phone          string `json:"phone"`
	AlternatePhone string `json:"alternate_phone"`
	DateOfBirth    string `json:"date_of_birth"`
	Gender         string `json:"gender"`
	Nationality    string `json:"nationality"`
	Address        string `json:"address"`
	Bio            string `json:"bio"`
	ImageURL       string `json:"image_url"`
}

type RegisterResponse struct {
	Email       string `json:"email"`
	RequiresOTP bool   `json:"requires_otp"`
}

type LoginResponse struct {
	User                 interface{} `json:"user,omitempty"`
	Token                string      `json:"token,omitempty"`
	RequiresTOTP         bool        `json:"requires_totp,omitempty"`
	TOTPToken            string      `json:"totp_token,omitempty"`
	PreferencesCompleted bool        `json:"preferences_completed"`
}

type ProfileResponse struct {
	ID             uint         `json:"id"`
	Email          string       `json:"email"`
	FirstName      string       `json:"first_name"`
	LastName       string       `json:"last_name"`
	MiddleName     string       `json:"middle_name"`
	Phone          string       `json:"phone"`
	AlternatePhone string       `json:"alternate_phone"`
	DateOfBirth    string       `json:"date_of_birth"`
	Gender         string       `json:"gender"`
	Nationality    string       `json:"nationality"`
	Address        string       `json:"address"`
	Bio            string       `json:"bio"`
	Role           string       `json:"role"`
	GoogleID       *string      `json:"google_id"`
	ImageURL       string       `json:"image_url"`
	Preferences    *Preferences `json:"preferences,omitempty"`
}

type PreferencesResponse struct {
	User User `json:"user"`
}

type InstitutionRegisterRequest struct {
	InstitutionName    string `json:"institution_name" binding:"required"`
	RegistrationNumber string `json:"registration_number"`
	Email              string `json:"email" binding:"required,email"`
	// ReferralCode is the invite code, carried to VerifyOTP the same way
	// RegisterRequest's is. See that field for why it has no binding tag.
	ReferralCode             string `json:"referral_code"`
	ContactNumber            string `json:"contact_number"`
	Province                 string `json:"province"`
	District                 string `json:"district"`
	LocalBody                string `json:"local_body"`
	OrganizationType         string `json:"organization_type"`
	PANNumber                string `json:"pan_number"`
	WebsiteURL               string `json:"website_url"`
	ContactPerson            string `json:"contact_person"`
	ContactPersonDesignation string `json:"contact_person_designation"`
	ContactPersonPhone       string `json:"contact_person_phone"`
}

type UpdateInstitutionRequest struct {
	InstitutionName          string      `json:"institution_name"`
	RegistrationNumber       string      `json:"registration_number"`
	Email                    string      `json:"email"`
	Location                 string      `json:"location"`
	Website                  string      `json:"website"`
	Level                    string      `json:"level"`
	Affiliation              string      `json:"affiliation"`
	OrganizationType         string      `json:"organization_type"`
	UniversityID             *uint       `json:"university_id"`
	IsSponsored              *bool       `json:"is_sponsored"`
	About                    string      `json:"about"`
	Vision                   string      `json:"vision"`
	Mission                  string      `json:"mission"`
	LogoURL                  string      `json:"logo_url"`
	BannerURL                string      `json:"banner_url"`
	CardImageURL             string      `json:"card_image_url"`
	ContactEmail             string      `json:"contact_email"`
	ContactPhone             string      `json:"contact_phone"`
	MapURL                   string      `json:"map_url"`
	FacebookURL              string      `json:"facebook_url"`
	InstagramURL             string      `json:"instagram_url"`
	TiktokURL                string      `json:"tiktok_url"`
	YoutubeURL               string      `json:"youtube_url"`
	LinkedinURL              string      `json:"linkedin_url"`
	NonUniversityAffiliation *string     `json:"non_university_affiliation"`
	Latitude                 *float64    `json:"latitude,omitempty"`
	Longitude                *float64    `json:"longitude,omitempty"`
	ProfileData              interface{} `json:"profile_data"`
}

type InstitutionDetailResponse struct {
	ID                       uint                   `json:"id"`
	InstitutionName          string                 `json:"institution_name"`
	Email                    string                 `json:"email"`
	RegistrationNumber       string                 `json:"registration_number"`
	Status                   string                 `json:"status"`
	Claimed                  bool                   `json:"claimed"`
	Verified                 bool                   `json:"verified"`
	Featured                 bool                   `json:"featured"`
	District                 string                 `json:"district"`
	WebsiteURL               string                 `json:"website_url"`
	LogoURL                  string                 `json:"logo_url"`
	BannerURL                string                 `json:"banner_url"`
	About                    string                 `json:"about"`
	Vision                   string                 `json:"vision"`
	Mission                  string                 `json:"mission"`
	Level                    string                 `json:"level"`
	Affiliation              string                 `json:"affiliation"`
	OrganizationType         string                 `json:"organization_type"`
	NonUniversityAffiliation string                 `json:"non_university_affiliation"`
	UniversityAffiliations   interface{}            `json:"university_affiliations"`
	ContactEmail             string                 `json:"contact_email"`
	ContactPhone             string                 `json:"contact_phone"`
	MapURL                   string                 `json:"map_url"`
	FacebookURL              string                 `json:"facebook_url"`
	InstagramURL             string                 `json:"instagram_url"`
	TiktokURL                string                 `json:"tiktok_url"`
	YoutubeURL               string                 `json:"youtube_url"`
	LinkedinURL              string                 `json:"linkedin_url"`
	CardImageURL             string                 `json:"card_image_url"`
	UniversityID             *uint                  `json:"university_id"`
	IsSponsored              bool                   `json:"is_sponsored"`
	Latitude                 *float64               `json:"latitude,omitempty"`
	Longitude                *float64               `json:"longitude,omitempty"`
	ProfileData              map[string]interface{} `json:"profile_data"`
}

type CreateInstitutionRequest struct {
	InstitutionName          string      `json:"institution_name" binding:"required"`
	RegistrationNumber       string      `json:"registration_number"`
	Location                 string      `json:"location"`
	Website                  string      `json:"website"`
	Level                    string      `json:"level"`
	Affiliation              string      `json:"affiliation"`
	OrganizationType         string      `json:"organization_type"`
	UniversityID             uint        `json:"university_id"`
	UniversityAffiliations   interface{} `json:"university_affiliations"`
	NonUniversityAffiliation string      `json:"non_university_affiliation"`
	LogoURL                  string      `json:"logo_url"`
	BannerURL                string      `json:"banner_url"`
	CardImageURL             string      `json:"card_image_url"`
	About                    string      `json:"about"`
	Vision                   string      `json:"vision"`
	Mission                  string      `json:"mission"`
	ContactEmail             string      `json:"contact_email"`
	ContactPhone             string      `json:"contact_phone"`
	MapURL                   string      `json:"map_url"`
	FacebookURL              string      `json:"facebook_url"`
	InstagramURL             string      `json:"instagram_url"`
	TiktokURL                string      `json:"tiktok_url"`
	YoutubeURL               string      `json:"youtube_url"`
	LinkedinURL              string      `json:"linkedin_url"`
	Videos                   interface{} `json:"videos"`
	OverviewData             interface{} `json:"overview_data"`
	LeadershipData           interface{} `json:"leadership_data"`
	CoursesData              interface{} `json:"courses_data"`
	ProgramsData             interface{} `json:"programs_data"`
	FacilitiesData           interface{} `json:"facilities_data"`
	AlumniData               interface{} `json:"alumni_data"`
	GalleryData              interface{} `json:"gallery_data"`
	DownloadsData            interface{} `json:"downloads_data"`
	FaqsData                 interface{} `json:"faqs_data"`
	BrochureData             interface{} `json:"brochure_data"`
}

type InstitutionApprovalRequest struct {
	InstitutionID   uint   `json:"institution_id" binding:"required"`
	Action          string `json:"action" binding:"required"` // "approved" or "rejected"
	RejectionReason string `json:"rejection_reason"`
}

type InstitutionLoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

type ScholarshipProviderRegisterRequest struct {
	ProviderName       string `json:"provider_name" binding:"required"`
	RegistrationNumber string `json:"registration_number" binding:"required"`
	Email              string `json:"email" binding:"required,email"`
	// ReferralCode is the invite code, carried to VerifyOTP the same way
	// RegisterRequest's is. See that field for why it has no binding tag.
	ReferralCode  string `json:"referral_code"`
	ContactNumber string `json:"contact_number"`
	PANNumber     string `json:"pan_number" binding:"omitempty,len=9,numeric"`
	WebsiteURL    string `json:"website_url"`
}

type ScholarshipProviderApprovalRequest struct {
	ProviderID uint   `json:"provider_id" binding:"required"`
	Action     string `json:"action" binding:"required"` // "approved" or "rejected"
}

type ScholarshipProviderLoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

type SuperadminRegisterRequest struct {
	Email      string `json:"email" binding:"required,email"`
	Password   string `json:"password" binding:"required,min=6"`
	FirstName  string `json:"first_name" binding:"required"`
	LastName   string `json:"last_name" binding:"required"`
	AccessCode string `json:"access_code" binding:"required"`
}

type SuperadminLoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

type UpdateProfileAccessRequest struct {
	ProfileAccess map[string]bool `json:"profile_access" binding:"required"`
}

type ClaimRegisterRequest struct {
	CollegeID          uint   `json:"college_id" binding:"required"`
	InstitutionName    string `json:"institution_name" binding:"required"`
	RegistrationNumber string `json:"registration_number"`
	Email              string `json:"email" binding:"required,email"`
	// ReferralCode is the invite code. This is an UNAUTHENTICATED public signup
	// route — a college claiming its own profile — so it is a genuine
	// user-creation path and a missed code here is a missed referral exactly as much
	// as a missed code on the student form is. It reaches the institution branch of
	// VerifyOTP, so the call site itself is shared; what this field buys is the
	// code's arrival.
	ReferralCode             string `json:"referral_code"`
	ContactNumber            string `json:"contact_number"`
	Province                 string `json:"province"`
	District                 string `json:"district"`
	LocalBody                string `json:"local_body"`
	OrganizationType         string `json:"organization_type"`
	PANNumber                string `json:"pan_number"`
	WebsiteURL               string `json:"website_url"`
	ContactPerson            string `json:"contact_person"`
	ContactPersonDesignation string `json:"contact_person_designation"`
	ContactPersonPhone       string `json:"contact_person_phone"`
}

type RejectClaimRequest struct {
	ClaimID         uint   `json:"claim_id" binding:"required"`
	RejectionReason string `json:"rejection_reason"`
}

type RecordPaymentRequest struct {
	PaymentDate string  `json:"payment_date" binding:"required"`
	PaidForDays int     `json:"paid_for_days" binding:"required"`
	Amount      float64 `json:"amount"`
	Remarks     string  `json:"remarks"`
}

type InstitutionFilter struct {
	Search        string `form:"search"`
	Type          string `form:"type"`
	PaymentStatus string `form:"payment_status"`
	Verification  string `form:"verification"`
	Claim         string `form:"claim"`
	Province      string `form:"province"`
	Level         string `form:"level"`
}

type SuperadminDashboardStats struct {
	TotalStudents       int64 `json:"total_students"`
	TotalInstitutions   int64 `json:"total_institutions"`
	TotalProviders      int64 `json:"total_providers"`
	PendingInstitutions int64 `json:"pending_institutions"`
	PendingProviders    int64 `json:"pending_providers"`
}

// DashboardOverview is everything the superadmin landing shows beyond the
// headline counts: where students are, who joined, what is waiting, and what
// just happened.
type DashboardOverview struct {
	PendingResources int64             `json:"pending_resources"`
	StudentsByLevel  []LevelCount      `json:"students_by_level"`
	NewestStudents   []NewStudent      `json:"newest_students"`
	PendingApprovals []PendingApproval `json:"pending_approvals"`
	RecentActivity   []ActivityEntry   `json:"recent_activity"`
}

// LevelCount is how many students sit at one education level. Students with no
// education entry are counted under "Not set" so the total always adds up.
type LevelCount struct {
	Level string `json:"level"`
	Count int64  `json:"count"`
}

// NewStudent is one row of the "Newest students" table.
type NewStudent struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Level     string    `json:"level"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// PendingApproval is one thing waiting on a superadmin. Kind is "institution",
// "provider" or "resource"; the dashboard sends the click to that queue.
type PendingApproval struct {
	Kind      string    `json:"kind"`
	ID        uint      `json:"id"`
	Title     string    `json:"title"`
	Sub       string    `json:"sub"`
	CreatedAt time.Time `json:"created_at"`
}

// ActivityEntry is a recent platform event, derived from real rows (signups and
// submissions): there is no separate audit log to read.
type ActivityEntry struct {
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

// Superadmin CRUD request types for programs, entrances, admission pages
type SuperadminCreateProgramRequest struct {
	InstitutionID       *uint  `json:"institution_id"`
	InstitutionName     string `json:"institution_name"`
	InstitutionLocation string `json:"institution_location"`
	InstitutionLink     string `json:"institution_link"`
	Fee                 string `json:"fee"`
	Eligibility         string `json:"eligibility"`
	Capacity            int    `json:"capacity"`
	Status              string `json:"status"`
	GlobalCourseID      uint   `json:"globalCourseId"`
}

type SuperadminUpdateProgramRequest struct {
	InstitutionID       *uint       `json:"institution_id"`
	InstitutionName     string      `json:"institution_name"`
	InstitutionLocation string      `json:"institution_location"`
	InstitutionLink     string      `json:"institution_link"`
	Fee                 string      `json:"fee"`
	Eligibility         string      `json:"eligibility"`
	Capacity            int         `json:"capacity"`
	Status              string      `json:"status"`
	GlobalCourseID      uint        `json:"globalCourseId"`
	WhoShouldChoose     interface{} `json:"whoShouldChoose"`
	Features            interface{} `json:"features"`
	FullTimeCourses     interface{} `json:"fullTimeCourses"`
	FeeItems            interface{} `json:"feeItems"`
}

type SuperadminCreateEntranceRequest struct {
	InstitutionID          *uint           `json:"institution_id"`
	InstitutionName        string          `json:"institution_name"`
	InstitutionLocation    string          `json:"institution_location"`
	InstitutionLink        string          `json:"institution_link"`
	InstitutionAffiliation string          `json:"institution_affiliation"`
	InstitutionLogo        string          `json:"institution_logo"`
	ExamMode               string          `json:"exam_mode"`
	ExamScope              string          `json:"exam_scope"`
	Title                  string          `json:"title" binding:"required"`
	Description            string          `json:"description"`
	Program                string          `json:"program"`
	Date                   string          `json:"date" binding:"required"`
	StartTime              string          `json:"start_time"`
	EndTime                string          `json:"end_time"`
	Duration               int             `json:"duration"`
	TotalMarks             int             `json:"total_marks"`
	PassingMarks           int             `json:"passing_marks"`
	TotalSeats             int             `json:"total_seats"`
	Instructions           string          `json:"instructions"`
	HeroBanner             string          `json:"hero_banner"`
	Questions              interface{}     `json:"questions"`
	Status                 string          `json:"status"`
	ApplicationFee         string          `json:"application_fee"`
	OverviewDetails        json.RawMessage `json:"overview_details"`
	ExamDateSchedules      json.RawMessage `json:"exam_date_schedules"`
	EligibilityList        json.RawMessage `json:"eligibility_list"`
	ApplicationSteps       json.RawMessage `json:"application_steps"`
	ExamPattern            json.RawMessage `json:"exam_pattern"`
	SubjectMarks           json.RawMessage `json:"subject_marks"`
	ModelSets              json.RawMessage `json:"model_sets"`
	UpcomingDates          json.RawMessage `json:"upcoming_dates"`
	ContactPersons         json.RawMessage `json:"contact_persons"`
	Faqs                   json.RawMessage `json:"faqs"`
	Email                  string          `json:"email"`
	ContactNumber          string          `json:"contact_number"`
	SocialLinks            json.RawMessage `json:"social_links"`
	ApplicationLink        string          `json:"application_link"`
	NoticeFile             string          `json:"notice_file"`
	EmbeddedMap            string          `json:"embedded_map"`
	RequiredDocuments      json.RawMessage `json:"required_documents"`
	ExaminationSchedule    json.RawMessage `json:"examination_schedule"`
	ProgramsOffered        json.RawMessage `json:"programs_offered"`
}

type SuperadminUpdateEntranceRequest struct {
	InstitutionID          *uint           `json:"institution_id"`
	InstitutionName        *string         `json:"institution_name"`
	InstitutionLocation    *string         `json:"institution_location"`
	InstitutionLink        *string         `json:"institution_link"`
	InstitutionAffiliation *string         `json:"institution_affiliation"`
	InstitutionLogo        *string         `json:"institution_logo"`
	ExamMode               *string         `json:"exam_mode"`
	ExamScope              *string         `json:"exam_scope"`
	Title                  *string         `json:"title"`
	Description            *string         `json:"description"`
	Program                *string         `json:"program"`
	Date                   *string         `json:"date"`
	StartTime              *string         `json:"start_time"`
	EndTime                *string         `json:"end_time"`
	Duration               *int            `json:"duration"`
	TotalMarks             *int            `json:"total_marks"`
	PassingMarks           *int            `json:"passing_marks"`
	TotalSeats             *int            `json:"total_seats"`
	Instructions           *string         `json:"instructions"`
	HeroBanner             *string         `json:"hero_banner"`
	Questions              interface{}     `json:"questions"`
	Status                 *string         `json:"status"`
	ApplicationFee         *string         `json:"application_fee"`
	OverviewDetails        json.RawMessage `json:"overview_details"`
	ExamDateSchedules      json.RawMessage `json:"exam_date_schedules"`
	EligibilityList        json.RawMessage `json:"eligibility_list"`
	ApplicationSteps       json.RawMessage `json:"application_steps"`
	ExamPattern            json.RawMessage `json:"exam_pattern"`
	SubjectMarks           json.RawMessage `json:"subject_marks"`
	ModelSets              json.RawMessage `json:"model_sets"`
	UpcomingDates          json.RawMessage `json:"upcoming_dates"`
	ContactPersons         json.RawMessage `json:"contact_persons"`
	Faqs                   json.RawMessage `json:"faqs"`
	Email                  *string         `json:"email"`
	ContactNumber          *string         `json:"contact_number"`
	SocialLinks            json.RawMessage `json:"social_links"`
	ApplicationLink        *string         `json:"application_link"`
	NoticeFile             *string         `json:"notice_file"`
	EmbeddedMap            *string         `json:"embedded_map"`
	RequiredDocuments      json.RawMessage `json:"required_documents"`
	ExaminationSchedule    json.RawMessage `json:"examination_schedule"`
	ProgramsOffered        json.RawMessage `json:"programs_offered"`
}

type SuperadminCreateAdmissionPageRequest struct {
	InstitutionID       *uint           `json:"institution_id"`
	InstitutionName     string          `json:"institution_name"`
	InstitutionLocation string          `json:"institution_location"`
	InstitutionLink     string          `json:"institution_link"`
	Data                json.RawMessage `json:"data"`
	Status              string          `json:"status"`
}

type SuperadminUpdateAdmissionPageRequest struct {
	InstitutionID       *uint           `json:"institution_id"`
	InstitutionName     string          `json:"institution_name"`
	InstitutionLocation string          `json:"institution_location"`
	InstitutionLink     string          `json:"institution_link"`
	Data                json.RawMessage `json:"data"`
	Status              *string         `json:"status"`
}

type SuperadminDeleteRequest struct {
	InstitutionID *uint `json:"institution_id"`
}

type DeletionStatusResponse struct {
	ScheduledDeletionAt *string `json:"scheduled_deletion_at,omitempty"`
	DaysRemaining       int     `json:"days_remaining,omitempty"`
}

type TOTPGenerateResponse struct {
	Secret  string `json:"secret"`
	QRURI   string `json:"qr_uri"`
	Account string `json:"account"`
}

type TOTPEnableRequest struct {
	Code string `json:"code" binding:"required"`
}

type TOTPDisableRequest struct {
	Password string `json:"password" binding:"required"`
	Code     string `json:"code" binding:"required"`
}

type TOTPVerifyLoginRequest struct {
	TempToken string `json:"temp_token" binding:"required"`
	Code      string `json:"code" binding:"required"`
}
