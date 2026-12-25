package university

import (
	"encoding/json"
	"errors"
	"strings"
)

var ErrNameRequired = errors.New("name is required")

func toUniversityResponse(uni University, colleges []College) UniversityResponse {
	ratingTotal := 0.0
	ratedCount := 0
	popularPrograms := make([]string, 0)
	seenPrograms := map[string]bool{}

	for _, college := range colleges {
		if college.Rating > 0 {
			ratingTotal += college.Rating
			ratedCount++
		}

		var featured []string
		if err := json.Unmarshal(college.FeaturedPrograms, &featured); err == nil {
			for _, program := range featured {
				name := strings.TrimSpace(program)
				if name == "" || seenPrograms[name] {
					continue
				}
				seenPrograms[name] = true
				popularPrograms = append(popularPrograms, name)
				if len(popularPrograms) >= 4 {
					break
				}
			}
		}
	}

	rating := uni.Rating
	if rating == 0 && ratedCount > 0 {
		rating = ratingTotal / float64(ratedCount)
	}

	return UniversityResponse{
		UpdatedAt:       uni.UpdatedAt,
		ID:              uni.ID,
		Name:            uni.Name,
		Logo:            uni.Logo,
		Location:        uni.Location,
		Rating:          rating,
		ReviewCount:     uni.ReviewCount,
		Type:            uni.Type,
		IsNepali:        uni.IsNepali,
		Rank:            uni.Rank,
		Verified:        uni.Verified,
		IsPopular:       uni.Popular,
		Status:          uni.Status,
		ProgramsCount:   uni.ProgramsCount,
		CollegesCount:   uni.CollegesCount,
		PopularPrograms: popularPrograms,
		Description:     uni.Description,
		Established:     uni.Established,
		Students:        uni.Students,
		Chancellor:      uni.Chancellor,
		ViceChancellor:  uni.ViceChancellor,
		Founder:         uni.Founder,
		Website:         uni.Website,
		Cover:           uni.Cover,
		About:           json.RawMessage(uni.About),
		Contact:         json.RawMessage(uni.Contact),
		Quick:           json.RawMessage(uni.Quick),
		Overview:        json.RawMessage(uni.Overview),
		Leadership:      json.RawMessage(uni.Leadership),
		Courses:         json.RawMessage(uni.Courses),
		Programs:        json.RawMessage(uni.Programs),
		Scholarships:    json.RawMessage(uni.Scholarships),
		Events:          json.RawMessage(uni.Events),
		News:            json.RawMessage(uni.News),
		Downloads:       json.RawMessage(uni.Downloads),
		Gallery:         json.RawMessage(uni.Gallery),
		Faculties:       json.RawMessage(uni.Faculties),
		Admissions:      json.RawMessage(uni.Admissions),
		OfficialNotices: json.RawMessage(uni.OfficialNotices),
		LatestNews:      json.RawMessage(uni.LatestNews),
		Reviews:         json.RawMessage(uni.Reviews),
	}
}

type Service struct {
	repo *Repository
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) GetUniversities(search, uniType, status string, popular bool, isNepali string, academic []string) ([]UniversityResponse, error) {
	universities, err := s.repo.FindAll(search, uniType, status, popular, isNepali, academic)
	if err != nil {
		return nil, err
	}

	responses := make([]UniversityResponse, 0, len(universities))
	for _, uni := range universities {
		colleges, err := s.repo.FindCollegesByUniversityID(uni.ID)
		if err != nil {
			return nil, err
		}
		responses = append(responses, toUniversityResponse(uni, colleges))
	}

	return responses, nil
}

func (s *Service) GetUniversityByID(id uint) (*UniversityResponse, []UniversityCollegeResponse, error) {
	uni, err := s.repo.FindByID(id)
	if err != nil {
		return nil, nil, err
	}

	colleges, err := s.repo.FindCollegesByUniversityID(uni.ID)
	if err != nil {
		return nil, nil, err
	}

	collegeResponses := make([]UniversityCollegeResponse, 0, len(colleges))
	for _, college := range colleges {
		collegeResponses = append(collegeResponses, UniversityCollegeResponse{
			ID:           college.ID,
			UniversityID: uni.ID,
			Name:         college.Name,
			Logo:         college.ImageURL,
			Rating:       college.Rating,
			Reviews:      college.Reviews,
			Affiliation:  uni.Name,
			Type:         college.CollegeType,
		})
	}

	response := toUniversityResponse(*uni, colleges)
	return &response, collegeResponses, nil
}

// AdminGetUniversityByID is the privileged single read: it goes through
// FindByIDFull, not the public FindByID, so it returns rows the public route
// does not. Platform-admin only; see access.go.
//
// The public GetUniversityByID above is NOT guarded and must not be — it is
// mounted on /api/v1/universities/:id with no auth at all.
func (s *Service) AdminGetUniversityByID(v Viewer, id uint) (*UniversityResponse, []UniversityCollegeResponse, error) {
	if err := s.authorizeCatalogue(v, "university admin read"); err != nil {
		return nil, nil, err
	}

	uni, err := s.repo.FindByIDFull(id)
	if err != nil {
		return nil, nil, err
	}

	colleges, err := s.repo.FindCollegesByUniversityID(uni.ID)
	if err != nil {
		return nil, nil, err
	}

	collegeResponses := make([]UniversityCollegeResponse, 0, len(colleges))
	for _, college := range colleges {
		collegeResponses = append(collegeResponses, UniversityCollegeResponse{
			ID:           college.ID,
			UniversityID: uni.ID,
			Name:         college.Name,
			Logo:         college.ImageURL,
			Rating:       college.Rating,
			Reviews:      college.Reviews,
			Affiliation:  uni.Name,
			Type:         college.CollegeType,
		})
	}

	response := toUniversityResponse(*uni, colleges)
	return &response, collegeResponses, nil
}

func (s *Service) GetUniversityFilterCounts(isNepali string) (*UniversityFilterCountsResponse, error) {
	return s.repo.GetFilterCounts(isNepali)
}

func (s *Service) GetUniversityTab(id uint, tab string) ([]byte, error) {
	return s.repo.GetTabData(id, tab)
}

func (s *Service) GetUniversityCourses(id uint, page, limit int, level string) ([]map[string]interface{}, int, error) {
	data, err := s.repo.GetTabData(id, "courses")
	if err != nil {
		return nil, 0, err
	}

	if len(data) == 0 {
		return []map[string]interface{}{}, 0, nil
	}

	var courses []map[string]interface{}
	if err := json.Unmarshal(data, &courses); err != nil {
		return nil, 0, err
	}

	// Filter by level if specified
	if level != "" && level != "all" {
		var filtered []map[string]interface{}
		for _, course := range courses {
			if courseLevel, ok := course["level"].(string); ok && courseLevel == level {
				filtered = append(filtered, course)
			}
		}
		courses = filtered
	}

	total := len(courses)
	start := (page - 1) * limit
	end := start + limit

	if start >= total {
		return []map[string]interface{}{}, total, nil
	}
	if end > total {
		end = total
	}

	return courses[start:end], total, nil
}

func (s *Service) GetUniversityScholarships(id uint, page, limit int, level string) ([]map[string]interface{}, int, error) {
	data, err := s.repo.GetTabData(id, "scholarships")
	if err != nil {
		return nil, 0, err
	}

	if len(data) == 0 {
		return []map[string]interface{}{}, 0, nil
	}

	var scholarships []map[string]interface{}
	if err := json.Unmarshal(data, &scholarships); err != nil {
		return nil, 0, err
	}

	// Filter by level if specified
	if level != "" && level != "all" {
		var filtered []map[string]interface{}
		for _, scholarship := range scholarships {
			if scholarshipLevel, ok := scholarship["level"].(string); ok && scholarshipLevel == level {
				filtered = append(filtered, scholarship)
			}
		}
		scholarships = filtered
	}

	total := len(scholarships)
	start := (page - 1) * limit
	end := start + limit

	if start >= total {
		return []map[string]interface{}{}, total, nil
	}
	if end > total {
		end = total
	}

	return scholarships[start:end], total, nil
}

// CreateUniversity adds a row to the platform's university directory.
// Platform-admin only; see access.go. University has no owner column, so not
// even an admin-created record records who added it.
func (s *Service) CreateUniversity(v Viewer, req CreateUniversityRequest) (*University, error) {
	if err := s.authorizeCatalogue(v, "university create"); err != nil {
		return nil, err
	}

	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, ErrNameRequired
	}

	// Restore soft-deleted university with same name if exists
	if existing, err := s.repo.FindDeletedByName(req.Name); err == nil && existing != nil {
		if err := s.repo.Restore(existing.ID); err != nil {
			return nil, err
		}
		existing.Name = req.Name
		existing.Logo = strings.TrimSpace(req.Logo)
		existing.Location = strings.TrimSpace(req.Location)
		existing.Type = strings.TrimSpace(req.Type)
		existing.IsNepali = req.IsNepali
		existing.Rank = req.Rank
		existing.Verified = req.Verified
		existing.Popular = req.Popular
		existing.Status = req.Status
		existing.Description = strings.TrimSpace(req.Description)
		existing.Established = strings.TrimSpace(req.Established)
		existing.Website = strings.TrimSpace(req.Website)
		existing.Cover = strings.TrimSpace(req.Cover)
		if err := s.repo.Update(existing); err != nil {
			return nil, err
		}
		return existing, nil
	}

	uni := &University{
		Name:           req.Name,
		Logo:           strings.TrimSpace(req.Logo),
		Location:       strings.TrimSpace(req.Location),
		Type:           strings.TrimSpace(req.Type),
		IsNepali:       req.IsNepali,
		Rank:           req.Rank,
		Rating:         req.Rating,
		ReviewCount:    req.ReviewCount,
		Verified:       req.Verified,
		Popular:        req.Popular,
		Status:         req.Status,
		ProgramsCount:  req.ProgramsCount,
		CollegesCount:  req.CollegesCount,
		Description:    strings.TrimSpace(req.Description),
		Established:    strings.TrimSpace(req.Established),
		Students:       strings.TrimSpace(req.Students),
		Chancellor:     strings.TrimSpace(req.Chancellor),
		ViceChancellor: strings.TrimSpace(req.ViceChancellor),
		Founder:        strings.TrimSpace(req.Founder),
		Website:        strings.TrimSpace(req.Website),
		Cover:          strings.TrimSpace(req.Cover),
	}

	if req.About != nil {
		if b, err := json.Marshal(req.About); err == nil {
			uni.About = b
		}
	}
	if req.Contact != nil {
		if b, err := json.Marshal(req.Contact); err == nil {
			uni.Contact = b
		}
	}
	if req.Quick != nil {
		if b, err := json.Marshal(req.Quick); err == nil {
			uni.Quick = b
		}
	}
	if req.Overview != nil {
		if b, err := json.Marshal(req.Overview); err == nil {
			uni.Overview = b
		}
	}
	if req.Leadership != nil {
		if b, err := json.Marshal(req.Leadership); err == nil {
			uni.Leadership = b
		}
	}
	if req.Courses != nil {
		if b, err := json.Marshal(req.Courses); err == nil {
			uni.Courses = b
		}
	}
	if req.Programs != nil {
		if b, err := json.Marshal(req.Programs); err == nil {
			uni.Programs = b
		}
	}
	if req.Scholarships != nil {
		if b, err := json.Marshal(req.Scholarships); err == nil {
			uni.Scholarships = b
		}
	}
	if req.Events != nil {
		if b, err := json.Marshal(req.Events); err == nil {
			uni.Events = b
		}
	}
	if req.News != nil {
		if b, err := json.Marshal(req.News); err == nil {
			uni.News = b
		}
	}
	if req.Downloads != nil {
		if b, err := json.Marshal(req.Downloads); err == nil {
			uni.Downloads = b
		}
	}
	if req.Gallery != nil {
		if b, err := json.Marshal(req.Gallery); err == nil {
			uni.Gallery = b
		}
	}
	if req.Faculties != nil {
		if b, err := json.Marshal(req.Faculties); err == nil {
			uni.Faculties = b
		}
	}
	if req.Admissions != nil {
		if b, err := json.Marshal(req.Admissions); err == nil {
			uni.Admissions = b
		}
	}
	if req.OfficialNotices != nil {
		if b, err := json.Marshal(req.OfficialNotices); err == nil {
			uni.OfficialNotices = b
		}
	}
	if req.LatestNews != nil {
		if b, err := json.Marshal(req.LatestNews); err == nil {
			uni.LatestNews = b
		}
	}
	if req.Reviews != nil {
		if b, err := json.Marshal(req.Reviews); err == nil {
			uni.Reviews = b
		}
	}

	err := s.repo.Create(uni)
	if err != nil {
		return nil, err
	}

	return uni, nil
}

// UpdateUniversity rewrites a university directory entry. Platform-admin only.
// Not merely because the route says /admin: the fields it can set include
// Verified, Popular, Rank and ReviewCount, which are the platform's curation of a
// public reference page. access.go.
func (s *Service) UpdateUniversity(v Viewer, id uint, req UpdateUniversityRequest) (*University, error) {
	if err := s.authorizeCatalogue(v, "university update"); err != nil {
		return nil, err
	}

	uni, err := s.repo.FindByIDFull(id)
	if err != nil {
		return nil, err
	}

	if req.Name != nil {
		uni.Name = strings.TrimSpace(*req.Name)
	}
	if req.Logo != nil {
		uni.Logo = strings.TrimSpace(*req.Logo)
	}
	if req.Location != nil {
		uni.Location = strings.TrimSpace(*req.Location)
	}
	if req.Type != nil {
		uni.Type = strings.TrimSpace(*req.Type)
	}
	if req.IsNepali != nil {
		uni.IsNepali = *req.IsNepali
	}
	if req.Rank != nil {
		uni.Rank = *req.Rank
	}
	if req.Rating != nil {
		uni.Rating = *req.Rating
	}
	if req.ReviewCount != nil {
		uni.ReviewCount = *req.ReviewCount
	}
	if req.Verified != nil {
		uni.Verified = *req.Verified
	}
	if req.Popular != nil {
		uni.Popular = *req.Popular
	}
	if req.Status != nil {
		uni.Status = *req.Status
	}
	if req.Description != nil {
		uni.Description = strings.TrimSpace(*req.Description)
	}
	if req.Established != nil {
		uni.Established = strings.TrimSpace(*req.Established)
	}
	if req.Students != nil {
		uni.Students = strings.TrimSpace(*req.Students)
	}
	if req.Chancellor != nil {
		uni.Chancellor = strings.TrimSpace(*req.Chancellor)
	}
	if req.ViceChancellor != nil {
		uni.ViceChancellor = strings.TrimSpace(*req.ViceChancellor)
	}
	if req.Founder != nil {
		uni.Founder = strings.TrimSpace(*req.Founder)
	}
	if req.Website != nil {
		uni.Website = strings.TrimSpace(*req.Website)
	}
	if req.Cover != nil {
		uni.Cover = strings.TrimSpace(*req.Cover)
	}
	if req.ProgramsCount != nil {
		uni.ProgramsCount = *req.ProgramsCount
	}
	if req.CollegesCount != nil {
		uni.CollegesCount = *req.CollegesCount
	}

	if req.About != nil {
		if b, err := json.Marshal(req.About); err == nil {
			uni.About = b
		}
	}
	if req.Contact != nil {
		if b, err := json.Marshal(req.Contact); err == nil {
			uni.Contact = b
		}
	}
	if req.Quick != nil {
		if b, err := json.Marshal(req.Quick); err == nil {
			uni.Quick = b
		}
	}
	if req.Overview != nil {
		if b, err := json.Marshal(req.Overview); err == nil {
			uni.Overview = b
		}
	}
	if req.Leadership != nil {
		if b, err := json.Marshal(req.Leadership); err == nil {
			uni.Leadership = b
		}
	}
	if req.Courses != nil {
		if b, err := json.Marshal(req.Courses); err == nil {
			uni.Courses = b
		}
	}
	if req.Programs != nil {
		if b, err := json.Marshal(req.Programs); err == nil {
			uni.Programs = b
		}
	}
	if req.Scholarships != nil {
		if b, err := json.Marshal(req.Scholarships); err == nil {
			uni.Scholarships = b
		}
	}
	if req.Events != nil {
		if b, err := json.Marshal(req.Events); err == nil {
			uni.Events = b
		}
	}
	if req.News != nil {
		if b, err := json.Marshal(req.News); err == nil {
			uni.News = b
		}
	}
	if req.Downloads != nil {
		if b, err := json.Marshal(req.Downloads); err == nil {
			uni.Downloads = b
		}
	}
	if req.Gallery != nil {
		if b, err := json.Marshal(req.Gallery); err == nil {
			uni.Gallery = b
		}
	}
	if req.Faculties != nil {
		if b, err := json.Marshal(req.Faculties); err == nil {
			uni.Faculties = b
		}
	}
	if req.Admissions != nil {
		if b, err := json.Marshal(req.Admissions); err == nil {
			uni.Admissions = b
		}
	}
	if req.OfficialNotices != nil {
		if b, err := json.Marshal(req.OfficialNotices); err == nil {
			uni.OfficialNotices = b
		}
	}
	if req.LatestNews != nil {
		if b, err := json.Marshal(req.LatestNews); err == nil {
			uni.LatestNews = b
		}
	}
	if req.Reviews != nil {
		if b, err := json.Marshal(req.Reviews); err == nil {
			uni.Reviews = b
		}
	}

	if strings.TrimSpace(uni.Name) == "" {
		return nil, ErrNameRequired
	}

	err = s.repo.Update(uni)
	if err != nil {
		return nil, err
	}

	return uni, nil
}

// DeleteUniversity soft-deletes a university. Platform-admin only. Soft, so the
// row is recoverable in the database, but there is no restore route and no record
// of who deleted it.
func (s *Service) DeleteUniversity(v Viewer, id uint) error {
	if err := s.authorizeCatalogue(v, "university delete"); err != nil {
		return err
	}

	_, err := s.repo.FindByIDFull(id)
	if err != nil {
		return err
	}
	return s.repo.Delete(id)
}

func (s *Service) GetAffiliatedColleges(universityID uint) (*AffiliatedCollegesResponse, error) {
	var uni University
	err := s.repo.db.Select("id, name").First(&uni, universityID).Error
	if err != nil {
		return nil, err
	}

	colleges, err := s.repo.FindAffiliatedColleges(universityID)
	if err != nil {
		return nil, err
	}

	return &AffiliatedCollegesResponse{
		University: &UniversityResponse{
			ID:   uni.ID,
			Name: uni.Name,
		},
		AffiliatedColleges: colleges,
		Total:              len(colleges),
	}, nil
}
