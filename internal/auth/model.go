package auth

import (
	"time"

	"studsphere/backend/internal/studentprefs"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type Preferences = studentprefs.Preferences

// InstitutionPreferences is an institution's onboarding data, stored as JSON.
// Students' answers have their own columns; see Preferences.
type InstitutionPreferences struct {
	Role                string                 `json:"role"`
	PreferenceFlow      string                 `json:"preference_flow"`
	Preferences         map[string]interface{} `json:"preferences"`
	CompletedAt         *time.Time             `json:"completed_at"`
	OnboardingCompleted bool                   `json:"onboarding_completed"`
}

type User struct {
	ID             uint           `gorm:"primarykey" json:"id"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `gorm:"index" json:"-"`
	Email          string         `gorm:"uniqueIndex;not null" json:"email" binding:"required,email"`
	Password       *string        `json:"-"`
	FirstName      string         `gorm:"not null" json:"first_name" binding:"required"`
	LastName       string         `gorm:"not null" json:"last_name" binding:"required"`
	MiddleName     string         `gorm:"default:''" json:"middle_name"`
	Phone          string         `gorm:"default:''" json:"phone"`
	AlternatePhone string         `gorm:"default:''" json:"alternate_phone"`
	DateOfBirth    string         `gorm:"default:''" json:"date_of_birth"`
	Gender         string         `gorm:"default:''" json:"gender"`
	Nationality    string         `gorm:"default:''" json:"nationality"`
	Address        string         `gorm:"type:text;default:''" json:"address"`
	Bio            string         `gorm:"type:text;default:''" json:"bio"`
	GoogleID       *string        `gorm:"uniqueIndex;default:null" json:"google_id"`
	ImageURL       string         `gorm:"default:''" json:"image_url"`
	// ReferralCode is this account's own invite code — the one it hands out. It is
	// NOT the code the account arrived with; that lives in user_referral.
	//
	// A pointer, nullable, with a UNIQUE index, for three reasons that pull in the
	// same direction:
	//
	//   - Nullable because the backfill is a SEPARATE, BATCHED migration over an
	//     existing table, so for a window after deploy some rows have a code and
	//     some do not. NOT NULL would fail every insert until the backfill ran, and
	//     AutoMigrate adding a NOT NULL column to a table with rows is exactly the
	//     kind of migration that has to be right first time.
	//   - Nullable so that a NULL is distinguishable from an empty string: "has no
	//     code yet" and "has an empty code" are different states and the backfill
	//     has to tell them apart.
	//   - Unique, because two accounts sharing a code means a referral credited to
	//     whichever of them the lookup happened to find. A unique index is the only
	//     thing that makes that impossible; a check in Go would race, and the
	//     codebase has already been bitten by exactly this shape twice (the
	//     UNIQUE (account_id, account_seq) the spec declared and no schema ever
	//     created).
	//
	// The index is on the column as stored, which is why generation and any
	// comparison must both go through utils.NormalizeReferralCode: the stored form
	// is upper-case and separator-free, so "Ab3dEf9" cannot become a second
	// spelling of an existing code that the index cannot see.
	//
	// 16 characters is ReferralCodeLength (10) with headroom, so a normalisation
	// change that lengthens a code does not need a migration to store it.
	ReferralCode        *string      `gorm:"type:varchar(16);uniqueIndex" json:"referral_code,omitempty"`
	Role                string       `gorm:"default:'student'" json:"role"`
	Status              string       `gorm:"default:'active'" json:"status"`
	LastLoginAt         *time.Time   `json:"last_login_at"`
	SuspendedUntil      *time.Time   `json:"suspended_until,omitempty"`
	ScheduledDeletionAt *time.Time   `json:"scheduled_deletion_at,omitempty"`
	TOTPSecret          string       `gorm:"default:''" json:"-"`
	TOTPEnabled         bool         `gorm:"default:false" json:"totp_enabled"`
	TOTPVerified        bool         `gorm:"default:false" json:"-"`
	Preferences         *Preferences `gorm:"embedded;embeddedPrefix:pref_" json:"preferences,omitempty"`
}

func (u *User) HashPassword(password string) error {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	hashedStr := string(hashedPassword)
	u.Password = &hashedStr
	return nil
}

func (u *User) CheckPassword(password string) error {
	if u.Password == nil {
		return bcrypt.ErrMismatchedHashAndPassword
	}
	return bcrypt.CompareHashAndPassword([]byte(*u.Password), []byte(password))
}

type InstitutionUser struct {
	ID                       uint                     `gorm:"primarykey" json:"id"`
	CreatedAt                time.Time                `json:"created_at"`
	UpdatedAt                time.Time                `json:"updated_at"`
	DeletedAt                gorm.DeletedAt           `gorm:"index" json:"-"`
	InstitutionName          string                   `gorm:"not null" json:"institution_name" binding:"required"`
	RegistrationNumber       *string                  `gorm:"uniqueIndex;default:null" json:"registration_number"`
	Email                    string                   `gorm:"uniqueIndex;not null" json:"email" binding:"required,email"`
	GoogleID                 *string                  `gorm:"uniqueIndex;default:null" json:"google_id"`
	Password                 *string                  `json:"-"`
	Role                     string                   `gorm:"default:'institution'" json:"role"`
	Status                   string                   `gorm:"default:'pending'" json:"status"`
	ContactNumber            string                   `gorm:"default:''" json:"contact_number"`
	ContactEmail             string                   `gorm:"default:''" json:"contact_email"`
	ContactPhone             string                   `gorm:"default:''" json:"contact_phone"`
	Province                 string                   `gorm:"default:''" json:"province"`
	District                 string                   `gorm:"default:''" json:"district"`
	LocalBody                string                   `gorm:"default:''" json:"local_body"`
	OrganizationType         string                   `gorm:"default:''" json:"organization_type"`
	PANNumber                string                   `gorm:"default:''" json:"pan_number"`
	WebsiteURL               string                   `gorm:"default:''" json:"website_url"`
	ContactPerson            string                   `gorm:"default:''" json:"contact_person"`
	ContactPersonDesignation string                   `gorm:"default:''" json:"contact_person_designation"`
	ContactPersonPhone       string                   `gorm:"default:''" json:"contact_person_phone"`
	RejectionReason          string                   `gorm:"default:''" json:"rejection_reason"`
	ProfileAccess            *string                  `gorm:"type:jsonb;default:'{}'" json:"profile_access"`
	LogoURL                  string                   `gorm:"default:''" json:"logo_url"`
	BannerURL                string                   `gorm:"default:''" json:"banner_url"`
	About                    string                   `gorm:"type:text" json:"about"`
	Vision                   string                   `gorm:"type:text" json:"vision"`
	Mission                  string                   `gorm:"type:text" json:"mission"`
	CollegeID                uint                     `gorm:"default:0" json:"college_id"`
	Level                    string                   `gorm:"default:''" json:"level"`
	Affiliation              string                   `gorm:"default:''" json:"affiliation"`
	UniversityID             *uint                    `gorm:"index" json:"university_id"`
	UniversityAffiliations   []byte                   `gorm:"type:jsonb;default:'[]'" json:"university_affiliations,omitempty"`
	NonUniversityAffiliation string                   `gorm:"default:''" json:"non_university_affiliation,omitempty"`
	IsSponsored              bool                     `gorm:"default:false" json:"is_sponsored"`
	Claimed                  bool                     `gorm:"default:false" json:"claimed"`
	Verified                 bool                     `gorm:"default:false" json:"verified"`
	VerifiedBy               string                   `gorm:"default:''" json:"verified_by"`
	VerifiedAt               *time.Time               `json:"verified_at"`
	Latitude                 *float64                 `json:"latitude,omitempty"`
	Longitude                *float64                 `json:"longitude,omitempty"`
	MapURL                   string                   `gorm:"default:''" json:"map_url"`
	FacebookURL              string                   `gorm:"default:''" json:"facebook_url"`
	InstagramURL             string                   `gorm:"default:''" json:"instagram_url"`
	TiktokURL                string                   `gorm:"default:''" json:"tiktok_url"`
	YoutubeURL               string                   `gorm:"default:''" json:"youtube_url"`
	LinkedinURL              string                   `gorm:"default:''" json:"linkedin_url"`
	CardImageURL             string                   `gorm:"default:''" json:"card_image_url"`
	ProfileData              *string                  `gorm:"type:jsonb;default:'{}'" json:"profile_data"`
	ProfileStatus            string                   `gorm:"type:varchar(20);default:'draft'" json:"profile_status"`
	Featured                 bool                     `gorm:"default:false" json:"featured"`
	Preferences              *InstitutionPreferences  `gorm:"type:jsonb;serializer:json;default:'null'" json:"preferences,omitempty"`
	Subscription             *InstitutionSubscription `gorm:"foreignKey:InstitutionID" json:"subscription,omitempty"`
}

type InstitutionSubscription struct {
	ID                uint       `gorm:"primarykey" json:"id"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	InstitutionID     uint       `gorm:"index;not null" json:"institution_id"`
	Status            string     `gorm:"default:'pending'" json:"status"`
	StartDate         *time.Time `json:"start_date"`
	ExpireDate        *time.Time `json:"expire_date"`
	LastPaymentDate   *time.Time `json:"last_payment_date"`
	LastPaymentAmount float64    `gorm:"default:0" json:"last_payment_amount"`
	Remarks           string     `gorm:"default:''" json:"remarks"`
}

func (u *InstitutionUser) HashPassword(password string) error {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	hashedStr := string(hashedPassword)
	u.Password = &hashedStr
	return nil
}

func (u *InstitutionUser) CheckPassword(password string) error {
	if u.Password == nil {
		return bcrypt.ErrMismatchedHashAndPassword
	}
	return bcrypt.CompareHashAndPassword([]byte(*u.Password), []byte(password))
}

type ScholarshipProviderUser struct {
	ID                 uint           `gorm:"primarykey" json:"id"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DeletedAt          gorm.DeletedAt `gorm:"index" json:"-"`
	ProviderName       string         `gorm:"not null" json:"provider_name" binding:"required"`
	RegistrationNumber string         `gorm:"uniqueIndex;not null" json:"registration_number" binding:"required"`
	Email              string         `gorm:"uniqueIndex;not null" json:"email" binding:"required,email"`
	ContactNumber      string         `json:"contact_number"`
	PANNumber          string         `json:"pan_number"`
	WebsiteURL         string         `json:"website_url"`
	LogoURL            *string        `gorm:"default:null" json:"logo_url"`
	Address            string         `gorm:"default:''" json:"address"`
	AboutText          string         `gorm:"type:text;default:''" json:"about_text"`
	Mission            string         `gorm:"type:text;default:''" json:"mission"`
	Values             string         `gorm:"type:text;default:''" json:"values"`
	GoogleID           *string        `gorm:"uniqueIndex;default:null" json:"google_id"`
	Password           *string        `json:"-"`
	Status             string         `gorm:"default:'pending'" json:"status"`
	Role               string         `gorm:"default:'scholarship_provider'" json:"role"`
	FounderName        string         `gorm:"column:founder_name;default:''" json:"founder_name"`
	FounderRole        string         `gorm:"column:founder_role;default:''" json:"founder_role"`
	FounderMessage     string         `gorm:"column:founder_message;type:text;default:''" json:"founder_message"`
	FounderImageURL    string         `gorm:"column:founder_image_url;default:''" json:"founder_image_url"`
	FacebookURL        string         `gorm:"column:facebook_url;default:''" json:"facebook_url"`
	InstagramURL       string         `gorm:"column:instagram_url;default:''" json:"instagram_url"`
	YoutubeURL         string         `gorm:"column:youtube_url;default:''" json:"youtube_url"`
	LinkedInURL        string         `gorm:"column:linkedin_url;default:''" json:"linkedin_url"`
	MapURL             string         `gorm:"column:map_url;type:text;default:''" json:"map_url"`
	BrochureURL        string         `gorm:"column:brochure_url;default:''" json:"brochure_url"`
	BannerURL          string         `gorm:"column:banner_url;default:''" json:"banner_url"`
}

func (u *ScholarshipProviderUser) HashPassword(password string) error {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	hashedStr := string(hashedPassword)
	u.Password = &hashedStr
	return nil
}

func (u *ScholarshipProviderUser) CheckPassword(password string) error {
	if u.Password == nil {
		return bcrypt.ErrMismatchedHashAndPassword
	}
	return bcrypt.CompareHashAndPassword([]byte(*u.Password), []byte(password))
}

type EducationEntry struct {
	ID              uint           `gorm:"primarykey" json:"id"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
	UserID          uint           `gorm:"index;not null" json:"user_id"`
	Level           string         `json:"level"`
	InstitutionName string         `json:"institution_name"`
	BoardUniversity string         `json:"board_university"`
	Country         string         `json:"country"`
	Stream          string         `json:"stream"`
	StartYear       string         `json:"start_year"`
	EndYear         string         `json:"end_year"`
	GradingSystem   string         `json:"grading_system"`
	Grade           string         `json:"grade"`
}

type UserSession struct {
	ID           uint           `gorm:"primarykey" json:"id"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`
	UserID       uint           `gorm:"index;not null" json:"user_id"`
	DeviceName   string         `gorm:"default:''" json:"device_name"`
	DeviceType   string         `gorm:"default:'web'" json:"device_type"`
	Browser      string         `gorm:"default:''" json:"browser"`
	IPAddress    string         `gorm:"default:''" json:"ip_address"`
	Location     string         `gorm:"default:''" json:"location"`
	IsCurrent    bool           `gorm:"-" json:"is_current"`
	LastActiveAt time.Time      `json:"last_active_at"`
	TokenHash    string         `gorm:"index" json:"-"`
}

type ProfileDocument struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
	UserID    uint           `gorm:"index;not null" json:"user_id"`
	FileName  string         `gorm:"not null" json:"file_name"`
	FileSize  int64          `gorm:"default:0" json:"file_size"`
	Type      string         `gorm:"default:'document'" json:"type"`
	MimeType  string         `gorm:"default:''" json:"mime_type"`
	URL       string         `gorm:"not null" json:"url"`
	// Status is pending, verified or rejected; a re-upload is a new, pending row.
	Status string `gorm:"type:varchar(16);not null;default:'pending'" json:"status"`
}
