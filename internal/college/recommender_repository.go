package college

import (
	"encoding/json"
	"math"
	"strings"

	"gorm.io/gorm"
)

// maxRecommendCandidates bounds each of the two sources.
// shortcut: everything is matched in memory; filter by level in SQL when the catalogue outgrows this.
const maxRecommendCandidates = 500

// facilityAnswers are the questionnaire answers that name a facility.
var facilityAnswers = []string{
	"Modern Labs & Technology", "Hostel & Accommodation", "Library & Learning Resources",
	"Cafeteria & Student Amenities", "Sports & Recreation",
}

type recommendAccount struct {
	ID                     uint
	CollegeID              uint
	Name                   string `gorm:"column:institution_name"`
	District               string
	Province               string
	Type                   string `gorm:"column:organization_type"`
	Logo                   string `gorm:"column:logo_url"`
	Verified               bool
	Affiliation            string
	UniversityAffiliations []byte
	Preferences            string
	Courses                []byte
	Facilities             []byte
}

// FindRecommendationCandidates returns every college, plus the public
// institution accounts that have no college row.
func (r *Repository) FindRecommendationCandidates() ([]recommendCandidate, error) {
	var colleges []College
	if err := r.db.Order("rating DESC NULLS LAST, reviews DESC, id").Limit(maxRecommendCandidates).Find(&colleges).Error; err != nil {
		return nil, err
	}
	collegeIDs := make([]uint, len(colleges))
	for i, c := range colleges {
		collegeIDs[i] = c.ID
	}

	// Only the needed profile keys: a whole profile can carry megabytes of images.
	accounts := r.db.Table("institution_users AS iu").
		Select(`iu.id, iu.college_id, iu.institution_name, iu.district, iu.province, iu.organization_type, iu.logo_url,
			iu.verified, iu.affiliation, iu.university_affiliations, CAST(iu.preferences AS TEXT) AS preferences,
			iu.profile_data->'courses_data' AS courses, iu.profile_data->'facilities_data' AS facilities`).
		Where("iu.deleted_at IS NULL")
	var linked, unlinked []recommendAccount
	if err := accounts.Session(&gorm.Session{}).Where("iu.college_id IN ?", collegeIDs).
		Order("iu.verified DESC, iu.claimed DESC, iu.id").Find(&linked).Error; err != nil {
		return nil, err
	}
	// The same rule as the public institution list.
	if err := accounts.Session(&gorm.Session{}).
		Joins("LEFT JOIN institution_settings s ON s.institution_id = iu.id").
		Where("COALESCE(iu.college_id, 0) = 0 AND iu.status = ? AND iu.profile_status = ?", "approved", "published").
		Where("s.public_profile = ? OR s.id IS NULL", true).
		Order("iu.verified DESC, iu.id").Limit(maxRecommendCandidates).Find(&unlinked).Error; err != nil {
		return nil, err
	}

	extras, err := r.recommendExtras(collegeIDs, append(linked, unlinked...))
	if err != nil {
		return nil, err
	}
	accountOf := map[uint]recommendAccount{}
	for _, account := range linked {
		if _, taken := accountOf[account.CollegeID]; !taken {
			accountOf[account.CollegeID] = account
		}
	}

	candidates := make([]recommendCandidate, 0, len(colleges)+len(unlinked))
	for _, c := range colleges {
		candidate := recommendCandidate{
			ID: int64(c.ID), Name: c.Name, Location: c.Location, Type: c.CollegeType, Logo: c.ImageURL, Verified: c.Verified,
			Affiliation: extras.affiliation(c.Affiliation, c.UniversityAffiliations, c.NonUniversityAffiliation),
			Facilities:  itemNames(c.Amenities), Scholarships: len(jsonItems(c.Scholarships)),
		}
		account := accountOf[c.ID] // the zero account when none is linked
		candidate.Programs = firstPrograms(account.Courses, c.Courses, extras.programs[account.ID], c.OfferedPrograms, c.FeaturedPrograms, c.ProgramsList)
		extras.apply(&candidate, account, c.ID)
		candidates = append(candidates, candidate)
	}
	for _, account := range unlinked {
		candidate := recommendCandidate{
			ID: -int64(account.ID), Name: account.Name, Location: account.District,
			Programs: firstPrograms(account.Courses, extras.programs[account.ID]),
		}
		extras.apply(&candidate, account, 0)
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

type recommendExtras struct {
	universities map[uint]string
	programs     map[uint][]byte // by institution, as JSON for firstPrograms
	scholarships map[uint]int    // by institution
	reviews      []recommendReview
}

type recommendReview struct {
	CollegeID     uint
	InstitutionID uint
	Ratings       []byte
}

func (r *Repository) recommendExtras(collegeIDs []uint, accounts []recommendAccount) (*recommendExtras, error) {
	extras := &recommendExtras{universities: map[uint]string{}, programs: map[uint][]byte{}, scholarships: map[uint]int{}}
	institutionIDs := make([]uint, len(accounts))
	for i, account := range accounts {
		institutionIDs[i] = account.ID
	}

	var universities []struct {
		ID   uint
		Name string
	}
	if err := r.db.Table("universities").Select("id, name").Where("deleted_at IS NULL").Find(&universities).Error; err != nil {
		return nil, err
	}
	for _, university := range universities {
		extras.universities[university.ID] = university.Name
	}

	var programs []struct {
		InstitutionID uint   `json:"-"`
		Name          string `json:"name"`
		Fee           string `json:"fee"`
		Eligibility   string `json:"eligibility"`
	}
	if err := r.db.Table("institution_programs").Select("institution_id, name, fee, eligibility").
		Where("institution_id IN ? AND status = ? AND deleted_at IS NULL", institutionIDs, "active").
		Order("id").Find(&programs).Error; err != nil {
		return nil, err
	}
	byInstitution := map[uint][]any{}
	for _, program := range programs {
		byInstitution[program.InstitutionID] = append(byInstitution[program.InstitutionID], program)
	}
	for id, list := range byInstitution {
		raw, err := json.Marshal(list)
		if err != nil {
			return nil, err
		}
		extras.programs[id] = raw
	}

	var scholarships []struct {
		InstitutionID uint
		Total         int
	}
	if err := r.db.Table("scholarships").Select("institution_id, COUNT(*) AS total").
		Where("institution_id IN ? AND status = ? AND deleted_at IS NULL", institutionIDs, "published").
		Group("institution_id").Find(&scholarships).Error; err != nil {
		return nil, err
	}
	for _, row := range scholarships {
		extras.scholarships[row.InstitutionID] = row.Total
	}

	return extras, r.db.Table("reviews").Select("college_id, institution_id, ratings").
		Where("is_published = ? AND deleted_at IS NULL", true).
		Where("college_id IN ? OR institution_id IN ?", collegeIDs, institutionIDs).
		Find(&extras.reviews).Error
}

func (e *recommendExtras) affiliation(named string, universityIDs []byte, other string) string {
	if named != "" {
		return named
	}
	var ids []uint
	var names []string
	_ = json.Unmarshal(universityIDs, &ids) // an unreadable list is an unlisted one
	for _, id := range ids {
		if name := e.universities[id]; name != "" {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		return strings.Join(names, ", ")
	}
	return other
}

// apply adds the institution account, which is the record colleges keep up to date.
func (e *recommendExtras) apply(c *recommendCandidate, account recommendAccount, collegeID uint) {
	c.InstitutionID = account.ID
	c.Province = account.Province
	c.Claims = account.Preferences
	c.Verified = c.Verified || account.Verified
	c.Scholarships += e.scholarships[account.ID]
	if account.Type != "" {
		c.Type = account.Type
	}
	if account.Logo != "" {
		c.Logo = account.Logo
	}
	if c.Affiliation == "" {
		c.Affiliation = e.affiliation(account.Affiliation, account.UniversityAffiliations, "")
	}
	c.Facilities = append(c.Facilities, itemNames(account.Facilities)...)
	for _, answer := range facilityAnswers {
		if strings.Contains(c.Claims, `"`+answer) {
			c.Facilities = append(c.Facilities, answer)
		}
	}

	var overall float64
	totals, counts := map[string]float64{}, map[string]float64{}
	for _, review := range e.reviews {
		mine := collegeID > 0 && review.CollegeID == collegeID || account.ID > 0 && review.InstitutionID == account.ID
		if !mine {
			continue
		}
		ratings := map[string]float64{}
		_ = json.Unmarshal(review.Ratings, &ratings)
		overall += averageRatings(ratings)
		c.Reviews++
		for category, rating := range ratings {
			totals[category] += rating
			counts[category]++
		}
	}
	if c.Reviews > 0 {
		c.Rating = math.Round(overall/float64(c.Reviews)*10) / 10
	}
	c.Ratings = map[string]float64{}
	for category, total := range totals {
		c.Ratings[category] = total / counts[category]
	}
}

func itemNames(raw []byte) []string {
	var names []string
	for _, item := range jsonItems(raw) {
		if name := firstText(item, "heading", "title", "name"); name != "" {
			names = append(names, name)
		}
	}
	return names
}
