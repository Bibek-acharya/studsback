package college

import (
	"encoding/json"
	"math"
	"time"
)

type comparisonInstitution struct {
	ID          uint
	LogoURL     string
	Verified    bool
	Claimed     bool
	Type        string `gorm:"column:organization_type"`
	ProfileData []byte
}

type comparisonScholarship struct {
	ID       uint      `json:"id"`
	Title    string    `json:"title"`
	Value    string    `json:"value,omitempty"`
	Deadline time.Time `json:"deadline,omitempty"`
}

type comparisonReviewRow struct {
	ID        uint
	Ratings   []byte
	Pros      string
	Cons      string
	Course    string
	CreatedAt time.Time
}

// BuildComparisonCollege takes institutionID only for an account with no college row;
// otherwise the account is the one linked to the college.
func (r *Repository) BuildComparisonCollege(college College, institutionID uint) (ComparisonCollege, error) {
	result := ComparisonCollege{
		College:      buildCollegeResponse(college),
		Facilities:   []string{},
		Scholarships: []interface{}{},
		Gallery:      []interface{}{},
		Reviews:      []ComparisonReview{},
	}
	if len(college.Amenities) > 0 {
		_ = json.Unmarshal(college.Amenities, &result.Facilities)
	}

	account, accountID := "college_id = ?", college.ID
	if institutionID > 0 {
		account, accountID = "id = ?", institutionID
	}
	var institution comparisonInstitution
	instErr := r.db.Table("institution_users").
		Select("id, logo_url, verified, claimed, COALESCE(organization_type, '') AS organization_type, profile_data").
		Where(account+" AND deleted_at IS NULL", accountID).
		Order("verified DESC, claimed DESC, id ASC").
		First(&institution).Error
	if instErr == nil {
		result.InstitutionID = institution.ID
		if institution.LogoURL != "" {
			result.LogoURL = institution.LogoURL
		}
		// The institution_users record is the live one institutions maintain;
		// the colleges row can be stale (empty type, unverified).
		if institution.Verified {
			result.College.Verified = true
		}
		if institution.Claimed {
			result.College.Claimed = true
		}
		if institution.Type != "" {
			result.College.CollegeType = institution.Type
		}
		applyInstitutionProfile(&result, institution.ProfileData)

		var scholarships []comparisonScholarship
		if err := r.db.Table("scholarships").
			Select("id, title, value, deadline").
			Where("institution_id = ? AND status = ? AND deleted_at IS NULL", institution.ID, "published").
			Order("created_at DESC").Find(&scholarships).Error; err != nil {
			return result, err
		}
		for _, scholarship := range scholarships {
			result.Scholarships = append(result.Scholarships, scholarship)
		}
	}

	if err := r.applyComparisonReviews(&result, college.ID, result.InstitutionID); err != nil {
		return result, err
	}
	return result, nil
}

func applyInstitutionProfile(result *ComparisonCollege, raw []byte) {
	if len(raw) == 0 {
		return
	}
	var profile struct {
		Facilities     []map[string]interface{} `json:"facilities_data"`
		FacilitiesData []map[string]interface{} `json:"facilitiesData"`
		Gallery        interface{}              `json:"gallery_data"`
		Courses        []map[string]interface{} `json:"courses_data"`
	}
	if json.Unmarshal(raw, &profile) != nil {
		return
	}
	facilities := profile.Facilities
	if len(facilities) == 0 {
		facilities = profile.FacilitiesData
	}
	for _, facility := range facilities {
		for _, key := range []string{"heading", "title", "name"} {
			if value, ok := facility[key].(string); ok && value != "" {
				result.Facilities = append(result.Facilities, value)
				break
			}
		}
	}
	if profile.Gallery != nil {
		result.Gallery = profile.Gallery
	}

	courseNames := make([]string, 0, len(profile.Courses))
	for _, course := range profile.Courses {
		for _, key := range []string{"courseName", "name", "title"} {
			if value, ok := course[key].(string); ok && value != "" {
				courseNames = append(courseNames, value)
				break
			}
		}
	}
	if len(courseNames) > 0 {
		result.College.Courses = courseNames
	}
}

func (r *Repository) applyComparisonReviews(result *ComparisonCollege, collegeID, institutionID uint) error {
	query := r.db.Table("reviews").Where("is_published = ? AND deleted_at IS NULL", true)
	if collegeID == 0 {
		query = query.Where("institution_id = ?", institutionID)
	} else if institutionID > 0 {
		query = query.Where("college_id = ? OR institution_id = ?", collegeID, institutionID)
	} else {
		query = query.Where("college_id = ?", collegeID)
	}

	var rows []comparisonReviewRow
	if err := query.Order("created_at DESC").Find(&rows).Error; err != nil {
		return err
	}

	var ratingTotal float64
	for _, row := range rows {
		ratings := map[string]float64{}
		_ = json.Unmarshal(row.Ratings, &ratings)
		rating := averageRatings(ratings)
		ratingTotal += rating
		result.Reviews = append(result.Reviews, ComparisonReview{
			ID: row.ID, Rating: rating, Ratings: ratings, Pros: row.Pros,
			Cons: row.Cons, Course: row.Course, CreatedAt: row.CreatedAt,
		})
	}
	result.ReviewCount = len(rows)
	if len(rows) > 0 {
		result.Rating = math.Round(ratingTotal/float64(len(rows))*10) / 10
	}
	return nil
}

func averageRatings(ratings map[string]float64) float64 {
	if overall, ok := ratings["overall"]; ok {
		return overall
	}
	if len(ratings) == 0 {
		return 0
	}
	var total float64
	for _, rating := range ratings {
		total += rating
	}
	return math.Round(total/float64(len(ratings))*10) / 10
}
