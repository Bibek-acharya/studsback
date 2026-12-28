package college

type CollegeMapDTO struct {
	ID        uint        `json:"id"`
	Name      string      `json:"name"`
	Slug      string      `json:"slug,omitempty"`
	Latitude  float64     `json:"latitude"`
	Longitude float64     `json:"longitude"`
	Logo      string      `json:"logo,omitempty"`
	Banner    string      `json:"banner,omitempty"`
	District  string      `json:"district,omitempty"`
	Province  string      `json:"province,omitempty"`
	Type      string      `json:"type,omitempty"`
	Rating    float64     `json:"rating"`
	Reviews   int         `json:"reviews"`
	Gallery   interface{} `json:"gallery"`
	Phone     string      `json:"phone,omitempty"`
}

// CollegeRecommendationBreakdown scores each part out of 100. A null part has no data behind it.
type CollegeRecommendationBreakdown struct {
	Course  int  `json:"course"`
	Fees    *int `json:"fees"`
	Place   *int `json:"place"`
	Quality *int `json:"quality"`
	Type    int  `json:"type"`
	Campus  *int `json:"campus"`
}

type CreateCollegeRequest struct {
	UniversityID     uint     `json:"university_id" binding:"required"`
	Name             string   `json:"name" binding:"required"`
	FullName         string   `json:"full_name"`
	Location         string   `json:"location" binding:"required"`
	Affiliation      string   `json:"affiliation"`
	CollegeType      string   `json:"type"`
	Verified         bool     `json:"verified"`
	Popular          bool     `json:"popular"`
	Rating           float64  `json:"rating"`
	Reviews          int      `json:"reviews"`
	Programs         int      `json:"programs"`
	Established      string   `json:"established"`
	Students         string   `json:"students"`
	Description      string   `json:"description"`
	Website          string   `json:"website"`
	Email            string   `json:"email"`
	Phone            string   `json:"phone"`
	ImageURL         string   `json:"image_url"`
	FeaturedPrograms []string `json:"featured_programs"`
	Amenities        []string `json:"amenities"`
	AcademicFitScore int      `json:"academic_fit_score"`
	CampusLifeScore  int      `json:"campus_life_score"`
	CareerFitScore   int      `json:"career_fit_score"`
	BalancedFitScore int      `json:"balanced_fit_score"`
	ProfileTags      []string `json:"profile_tags"`
	Latitude         *float64 `json:"latitude,omitempty"`
	Longitude        *float64 `json:"longitude,omitempty"`
}

type UpdateCollegeRequest struct {
	UniversityID     *uint    `json:"university_id"`
	Name             string   `json:"name"`
	FullName         string   `json:"full_name"`
	Location         string   `json:"location"`
	Affiliation      string   `json:"affiliation"`
	CollegeType      string   `json:"type"`
	Verified         *bool    `json:"verified"`
	Popular          *bool    `json:"popular"`
	Rating           *float64 `json:"rating"`
	Reviews          *int     `json:"reviews"`
	Programs         *int     `json:"programs"`
	Established      string   `json:"established"`
	Students         string   `json:"students"`
	Description      string   `json:"description"`
	Website          string   `json:"website"`
	Email            string   `json:"email"`
	Phone            string   `json:"phone"`
	ImageURL         string   `json:"image_url"`
	FeaturedPrograms []string `json:"featured_programs"`
	Amenities        []string `json:"amenities"`
	AcademicFitScore *int     `json:"academic_fit_score"`
	CampusLifeScore  *int     `json:"campus_life_score"`
	CareerFitScore   *int     `json:"career_fit_score"`
	BalancedFitScore *int     `json:"balanced_fit_score"`
	ProfileTags      []string `json:"profile_tags"`
	Latitude         *float64 `json:"latitude,omitempty"`
	Longitude        *float64 `json:"longitude,omitempty"`
}

type CollegeResponse struct {
	ID                       uint        `json:"id"`
	CreatedAt                interface{} `json:"created_at"`
	UpdatedAt                interface{} `json:"updated_at"`
	Name                     string      `json:"name"`
	FullName                 string      `json:"full_name,omitempty"`
	Location                 string      `json:"location"`
	Affiliation              string      `json:"affiliation"`
	CollegeType              string      `json:"type"`
	Verified                 bool        `json:"verified"`
	Claimed                  bool        `json:"claimed"`
	Popular                  bool        `json:"popular"`
	Featured                 bool        `json:"featured"`
	Rating                   float64     `json:"rating"`
	Reviews                  int         `json:"reviews"`
	Programs                 int         `json:"programs"`
	Established              string      `json:"established,omitempty"`
	Students                 string      `json:"students,omitempty"`
	Description              string      `json:"description,omitempty"`
	Website                  string      `json:"website,omitempty"`
	Email                    string      `json:"email,omitempty"`
	Phone                    string      `json:"phone,omitempty"`
	ImageURL                 string      `json:"image_url,omitempty"`
	FeaturedPrograms         interface{} `json:"featured_programs,omitempty"`
	Amenities                interface{} `json:"amenities,omitempty"`
	Courses                  interface{} `json:"courses,omitempty"`
	Scholarships             interface{} `json:"scholarships,omitempty"`
	Gallery                  interface{} `json:"gallery,omitempty"`
	ProgramsList             interface{} `json:"programs_list,omitempty"`
	About                    interface{} `json:"about,omitempty"`
	Admissions               interface{} `json:"admissions,omitempty"`
	AdmissionCards           interface{} `json:"admission_cards,omitempty"`
	OfferedPrograms          interface{} `json:"offered_programs,omitempty"`
	Alumni                   interface{} `json:"alumni,omitempty"`
	Departments              interface{} `json:"departments,omitempty"`
	CollegeReviews           interface{} `json:"college_reviews,omitempty"`
	AcademicFitScore         int         `json:"academic_fit_score"`
	CampusLifeScore          int         `json:"campus_life_score"`
	CareerFitScore           int         `json:"career_fit_score"`
	BalancedFitScore         int         `json:"balanced_fit_score"`
	ProfileTags              interface{} `json:"profile_tags,omitempty"`
	Latitude                 *float64    `json:"latitude,omitempty"`
	Longitude                *float64    `json:"longitude,omitempty"`
	UniversityAffiliations   interface{} `json:"university_affiliations,omitempty"`
	NonUniversityAffiliation string      `json:"non_university_affiliation,omitempty"`
	OffersCourse             bool        `json:"offersCourse,omitempty"`
}

type PaginationInfo struct {
	Page       int   `json:"page"`
	PageSize   int   `json:"pageSize"`
	Total      int64 `json:"total"`
	TotalPages int64 `json:"totalPages"`
}

type CollegeListResponse struct {
	Colleges   []CollegeResponse `json:"colleges"`
	Pagination PaginationInfo    `json:"pagination"`
}

type ComparisonReview struct {
	ID        uint               `json:"id"`
	Rating    float64            `json:"rating"`
	Ratings   map[string]float64 `json:"ratings"`
	Pros      string             `json:"pros"`
	Cons      string             `json:"cons"`
	Course    string             `json:"course"`
	CreatedAt interface{}        `json:"created_at"`
}

type ComparisonCollege struct {
	College       CollegeResponse    `json:"college"`
	InstitutionID uint               `json:"institution_id,omitempty"`
	LogoURL       string             `json:"logo_url,omitempty"`
	Facilities    []string           `json:"facilities"`
	Scholarships  []interface{}      `json:"scholarships"`
	Gallery       interface{}        `json:"gallery"`
	Rating        float64            `json:"rating"`
	ReviewCount   int                `json:"review_count"`
	Reviews       []ComparisonReview `json:"reviews"`
}

type CollegeComparisonResponse struct {
	College1 ComparisonCollege `json:"college1"`
	College2 ComparisonCollege `json:"college2"`
}

type CollegeFilters struct {
	UniversityID    string
	Location        string
	Affiliation     string
	Type            string
	Academic        []string
	Program         []string
	Province        []string
	District        []string
	Local           []string
	Scholarship     []string
	Facilities      []string
	FeeMax          int
	Verified        string
	Popular         string
	DirectAdmission bool
	MinRating       string
	Search          string
	CourseID        string
	Sort            string
	Order           string
	Page            int
	PageSize        int
}

type FeaturedCollegesResponse struct {
	Colleges []CollegeResponse `json:"colleges"`
}

type CollegeFilterCountsResponse struct {
	Total           int64            `json:"total"`
	TypeCounts      map[string]int64 `json:"type_counts"`
	TypeCountsByID  map[string]int64 `json:"type_counts_by_id"`
	FacetCountsByID map[string]int64 `json:"facet_counts_by_id"`
	Featured        int64            `json:"featured"`
	Verified        int64            `json:"verified"`
	Popular         int64            `json:"popular"`
}

// CollegeRecommenderRequest holds the student's answers. An empty answer never counts against a college.
type CollegeRecommenderRequest struct {
	Level      string   `json:"level" binding:"required,oneof=+2 Bachelor Master"`
	Before     string   `json:"before"`
	Goal       string   `json:"goal"`
	Work       string   `json:"work"`
	Field      string   `json:"field"`
	Like       string   `json:"like"`
	GPA        float64  `json:"gpa" binding:"min=0,max=4"`
	Budget     int      `json:"budget" binding:"required,min=1"` // rupees a year, without hostel
	Aid        string   `json:"aid"`
	Province   string   `json:"province"`
	District   string   `json:"district"`
	Stay       string   `json:"stay"`
	Trip       string   `json:"trip"`
	Shift      string   `json:"shift"`
	Type       string   `json:"type"`
	University string   `json:"university"`
	Care       []string `json:"care" binding:"max=3"`
	Must       []string `json:"must" binding:"max=9,dive,oneof=library computer science wifi cafe sports bus hall clubs"`
}

type CollegeRecommendationReason struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

type CollegeRecommendationCourse struct {
	Name     string `json:"name"`
	CanApply string `json:"can_apply"` // yes, check or no
}

type CollegeRecommendationResult struct {
	ID            int64                          `json:"id"` // negative: an institution account with no college row
	InstitutionID uint                           `json:"institution_id,omitempty"`
	Name          string                         `json:"name"`
	Location      string                         `json:"location"`
	Type          string                         `json:"type"`
	Logo          string                         `json:"logo"`
	Verified      bool                           `json:"verified"`
	Affiliation   string                         `json:"affiliation"`
	Rating        float64                        `json:"rating"`
	Reviews       int                            `json:"reviews"`
	Course        string                         `json:"course"`
	YearlyFee     int                            `json:"yearly_fee"` // 0 when not listed
	Duration      string                         `json:"duration"`
	ClassTime     string                         `json:"class_time"`
	CanApply      string                         `json:"can_apply"`
	Hostel        bool                           `json:"hostel"`
	Courses       []CollegeRecommendationCourse  `json:"courses"` // every course at the asked level
	MatchScore    int                            `json:"match_score"`
	Reasons       []CollegeRecommendationReason  `json:"reasons"`
	Breakdown     CollegeRecommendationBreakdown `json:"breakdown"`
}

type CollegeRecommendResponse struct {
	Recommendations []CollegeRecommendationResult `json:"recommendations"`
}
