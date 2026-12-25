package education

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"studsphere/backend/internal/shared/utils"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// SaveEntranceReminder upserts a bookmark so the student gets notified of entrance updates.
func (r *Repository) SaveEntranceReminder(userID, entranceID uint) error {
	// Check if already exists
	var count int64
	r.db.Table("bookmarks").Where("user_id = ? AND item_id = ? AND type = ?", userID, entranceID, "entrance").Count(&count)
	if count > 0 {
		return nil // already subscribed
	}
	return r.db.Exec(
		"INSERT INTO bookmarks (user_id, item_id, type, created_at) VALUES (?, ?, 'entrance', NOW())",
		userID, entranceID,
	).Error
}

func (r *Repository) FindTopRatedColleges(limit int) ([]College, error) {
	var colleges []College
	err := r.db.Preload("University").Order("rating desc").Limit(limit).Find(&colleges).Error
	return colleges, err
}

func (r *Repository) FindExams() ([]Exam, error) {
	var exams []Exam
	err := r.db.Find(&exams).Error
	return exams, err
}

func (r *Repository) FindExamByID(id string) (*Exam, error) {
	var exam Exam
	err := r.db.Where("id = ? OR slug = ?", id, id).First(&exam).Error
	if err != nil {
		return nil, err
	}
	return &exam, nil
}

// CoursePaginationMeta for courses
type CoursePaginationMeta struct {
	Total int64 `json:"total"`
	Page  int   `json:"page"`
	Limit int   `json:"limit"`
	Pages int64 `json:"pages"`
}

func (r *Repository) FindCoursesFiltered(page, limit int, search, level, field, affiliation string) ([]Course, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	offset := (page - 1) * limit

	query := r.db.Model(&Course{}).
		Where("is_global = ? AND status = ?", true, "published")

	if search != "" {
		clause, args := utils.TokenizedMatchSQL(search, []string{
			"title", "short_title", "description", "field", "field_of_study",
			"level", "non_university_affiliation",
		})
		if clause != "" {
			query = query.Where(clause, args...)
		}
	}
	if level != "" {
		query = query.Where("level = ?", level)
	}
	if field != "" {
		query = query.Where("field = ?", field)
	}
	if affiliation != "" {
		query = query.Where("affiliation = ?", affiliation)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var courses []Course
	err := query.Order("LOWER(title) asc").Offset(offset).Limit(limit).Find(&courses).Error
	return courses, total, err
}

// FindPublishedGlobalCourses returns every published global course matching the
// search term. The course finder paginates client-side over the full result set,
// so a hard LIMIT here silently dropped matches with no indication in the UI.
func (r *Repository) FindPublishedGlobalCourses(search string) ([]Course, error) {
	var courses []Course
	query := r.db.Model(&Course{}).
		Where("is_global = ? AND status = ?", true, "published")
	if search != "" {
		clause, args := utils.TokenizedMatchSQL(search, []string{
			"title", "short_title", "description", "field", "field_of_study",
			"level", "non_university_affiliation",
		})
		if clause != "" {
			query = query.Where(clause, args...)
		}
	}
	err := query.Order("LOWER(title) asc").Find(&courses).Error
	return courses, err
}

func (r *Repository) FindInstitutionProgramsByInstitutionID(instID uint) ([]InstitutionProgramEntry, error) {
	var entries []InstitutionProgramEntry
	err := r.db.Table("institution_programs").
		Select(`institution_programs.id, institution_programs.name as program_name, institution_programs.description,
			institution_programs.duration, institution_programs.fee, institution_programs.banner_url,
			institution_programs.data, institution_programs.global_course_id,
			COALESCE(NULLIF(iu.institution_name, ''), institution_programs.institution_name) as institution_name,
			iu.logo_url as institution_logo,
			COALESCE(NULLIF(iu.district, ''), institution_programs.institution_location) as institution_location,
			institution_programs.institution_link`).
		Joins("LEFT JOIN institution_users iu ON iu.id = institution_programs.institution_id").
		Where("institution_programs.institution_id = ? AND institution_programs.status = ? AND institution_programs.deleted_at IS NULL", instID, "active").
		Order("institution_programs.created_at DESC").
		Find(&entries).Error
	return entries, err
}

type InstitutionProgramEntry struct {
	ID                  uint    `json:"id"`
	ProgramName         string  `json:"name"`
	Description         string  `json:"description"`
	Duration            string  `json:"duration"`
	Fee                 string  `json:"fee"`
	BannerURL           string  `json:"banner_url"`
	InstitutionName     string  `json:"institution_name"`
	InstitutionLogo     string  `json:"institution_logo"`
	InstitutionLocation string  `gorm:"column:institution_location" json:"institution_location"`
	InstitutionLink     string  `gorm:"column:institution_link" json:"institution_link"`
	Data                *string `gorm:"column:data" json:"data"`
	GlobalCourseID      *uint   `gorm:"column:global_course_id" json:"globalCourseId"`
}

func (r *Repository) FindPublishedInstitutionPrograms(search, level string) ([]InstitutionProgramEntry, error) {
	var entries []InstitutionProgramEntry
	query := r.db.Table("institution_programs").
		Select(`institution_programs.id, institution_programs.name as program_name, institution_programs.description,
			institution_programs.duration, institution_programs.fee, institution_programs.banner_url,
			institution_programs.data,
			COALESCE(NULLIF(iu.institution_name, ''), institution_programs.institution_name) as institution_name,
			iu.logo_url as institution_logo,
			COALESCE(NULLIF(iu.district, ''), institution_programs.institution_location) as institution_location,
			institution_programs.institution_link`).
		Joins("LEFT JOIN institution_users iu ON iu.id = institution_programs.institution_id").
		Where("institution_programs.status = ? AND institution_programs.deleted_at IS NULL", "active")
	if search != "" {
		query = query.Where("institution_programs.name ILIKE ?", "%"+search+"%")
	}
	err := query.Order("institution_programs.created_at DESC").Find(&entries).Error
	return entries, err
}

func (r *Repository) FindPublishedInstitutionProgramByID(id uint) (*InstitutionProgramEntry, error) {
	var entry InstitutionProgramEntry
	err := r.db.Table("institution_programs").
		Select(`institution_programs.id, institution_programs.name as program_name, institution_programs.description,
			institution_programs.duration, institution_programs.fee, institution_programs.banner_url,
			institution_programs.data, institution_programs.global_course_id,
			iu.institution_name, iu.logo_url as institution_logo, iu.district as institution_location`).
		Joins("LEFT JOIN institution_users iu ON iu.id = institution_programs.institution_id").
		Where("institution_programs.id = ? AND institution_programs.status = ? AND institution_programs.deleted_at IS NULL", id, "active").
		First(&entry).Error
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

func (r *Repository) FindCourses() ([]Course, error) {
	var courses []Course
	err := r.db.Where("is_global = ? AND status = ?", true, "published").
		Order("LOWER(title) asc").
		Find(&courses).Error
	return courses, err
}

func (r *Repository) CountInstitutionsOfferingCourse(courseID uint) (int64, error) {
	var count int64
	err := r.db.Model(&InstitutionProgramEntry{}).
		Table("institution_programs").
		Distinct("institution_id").
		Where("global_course_id = ? AND status = ? AND deleted_at IS NULL", courseID, "active").
		Count(&count).Error
	return count, err
}

// CourseFilterCounts for filter sidebar
type CourseFilterCounts struct {
	LevelCount       map[string]int64 `json:"level_counts"`
	FieldCount       map[string]int64 `json:"field_counts"`
	AffiliationCount map[string]int64 `json:"affiliation_counts"`
	Total            int64            `json:"total"`
}

func (r *Repository) GetCourseFilterCounts() (*CourseFilterCounts, error) {
	counts := &CourseFilterCounts{
		LevelCount:       make(map[string]int64),
		FieldCount:       make(map[string]int64),
		AffiliationCount: make(map[string]int64),
	}

	baseQuery := r.db.Model(&Course{}).Where("is_global = ? AND status = ?", true, "published")

	// Level counts
	var levels []struct {
		Level string
		Count int64
	}
	baseQuery.Select("level, COUNT(*) as count").Group("level").Find(&levels)
	for _, l := range levels {
		counts.LevelCount[l.Level] = l.Count
	}

	// Field counts
	var fields []struct {
		Field string
		Count int64
	}
	baseQuery.Select("field, COUNT(*) as count").Group("field").Find(&fields)
	for _, f := range fields {
		counts.FieldCount[f.Field] = f.Count
	}

	// Affiliation counts
	var affils []struct {
		Affiliation string
		Count       int64
	}
	baseQuery.Select("affiliation, COUNT(*) as count").Group("affiliation").Find(&affils)
	for _, a := range affils {
		counts.AffiliationCount[a.Affiliation] = a.Count
	}

	// Total
	baseQuery.Count(&counts.Total)

	return counts, nil
}

func (r *Repository) FindCourseByIDOnly(id uint) (*Course, error) {
	var course Course
	err := r.db.First(&course, id).Error
	if err != nil {
		return nil, err
	}
	return &course, nil
}

func (r *Repository) FindCourseByID(id string) (*Course, error) {
	var course Course
	err := r.db.First(&course, id).Error
	if err != nil {
		return nil, err
	}
	return &course, nil
}

func (r *Repository) CreateCourse(course *Course) error {
	return r.db.Create(course).Error
}

func (r *Repository) UpdateCourse(course *Course) error {
	return r.db.Save(course).Error
}

func (r *Repository) DeleteCourse(courseID uint) error {
	result := r.db.Delete(&Course{}, courseID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) FindAllCoursesAdmin(page, limit int, level, search string) ([]Course, int64, error) {
	var courses []Course
	var total int64
	query := r.db.Model(&Course{}).
		Joins("LEFT JOIN affiliations ON affiliations.id = courses.affiliation_id")
	if level != "" {
		query = query.Where("courses.level = ?", level)
	}
	if search != "" {
		clause, args := utils.TokenizedMatchSQL(search, []string{
			"courses.title", "courses.short_title", "courses.description",
			"courses.field", "courses.field_of_study", "courses.level",
			"courses.non_university_affiliation", "affiliations.name",
		})
		if clause != "" {
			query = query.Where(clause, args...)
		}
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * limit
	err := query.Order("courses.created_at desc").Offset(offset).Limit(limit).Find(&courses).Error
	return courses, total, err
}

func (r *Repository) FindPendingCourses(page, limit int) ([]Course, int64, error) {
	var courses []Course
	var total int64
	query := r.db.Model(&Course{}).Where("is_global = ? AND status = ?", false, "draft")
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * limit
	err := query.Order("created_at desc").Offset(offset).Limit(limit).Find(&courses).Error
	return courses, total, err
}

func (r *Repository) SetCoursePublished(id uint) error {
	return r.db.Model(&Course{}).Where("id = ?", id).Updates(map[string]interface{}{
		"is_global": true,
		"status":    "published",
	}).Error
}

func (r *Repository) CountCourseOfferingColleges(courseID uint) (int64, error) {
	var count int64
	err := r.db.Model(&CollegeUniversityCourse{}).
		Distinct("college_id").
		Where("course_id = ?", courseID).
		Count(&count).Error
	return count, err
}

func (r *Repository) FindRelatedCourses(excludeID uint, field, level string, limit int) ([]Course, error) {
	var courses []Course
	err := r.db.
		Where("id <> ?", excludeID).
		Where("field = ? OR level = ?", field, level).
		Order("id asc").
		Limit(limit).
		Find(&courses).Error
	return courses, err
}

func (r *Repository) FindFallbackCourses(excludeID uint, limit int) ([]Course, error) {
	var courses []Course
	err := r.db.
		Where("id <> ?", excludeID).
		Order("id asc").
		Limit(limit).
		Find(&courses).Error
	return courses, err
}

func (r *Repository) FindCoursesByLevel(level string, page, limit int) ([]Course, int64, error) {
	var courses []Course
	var total int64

	r.db.Model(&Course{}).Where("is_global = ? AND level = ? AND status = ?", true, level, "published").Count(&total)

	offset := (page - 1) * limit
	err := r.db.Model(&Course{}).Where("is_global = ? AND level = ? AND status = ?", true, level, "published").Offset(offset).Limit(limit).Order("title ASC").Find(&courses).Error
	return courses, total, err
}

func (r *Repository) FindCoursesByAffiliation(affiliationID uint, page, limit int) ([]Course, int64, error) {
	var courses []Course
	var total int64

	r.db.Model(&Course{}).Where("is_global = ? AND affiliation_id = ? AND status = ?", true, affiliationID, "published").Count(&total)

	offset := (page - 1) * limit
	err := r.db.Model(&Course{}).Where("is_global = ? AND affiliation_id = ? AND status = ?", true, affiliationID, "published").Offset(offset).Limit(limit).Order("title ASC").Find(&courses).Error
	return courses, total, err
}

func (r *Repository) FindSecondaryCourses(page, limit int) ([]Course, int64, error) {
	var courses []Course
	var total int64

	r.db.Model(&Course{}).Where("is_global = ? AND affiliation_id IS NULL AND status = ?", true, "published").Count(&total)

	offset := (page - 1) * limit
	err := r.db.Model(&Course{}).Where("is_global = ? AND affiliation_id IS NULL AND status = ?", true, "published").Offset(offset).Limit(limit).Order("title ASC").Find(&courses).Error
	return courses, total, err
}

func (r *Repository) FindCourseByIDWithAffiliation(id uint) (*Course, *Affiliation, error) {
	var course Course
	err := r.db.First(&course, id).Error
	if err != nil {
		return nil, nil, err
	}

	var affiliation *Affiliation
	if course.AffiliationID != nil {
		affiliation = &Affiliation{}
		if err := r.db.First(affiliation, *course.AffiliationID).Error; err != nil {
			return &course, nil, err
		}
	}

	return &course, affiliation, nil
}

func (r *Repository) FindAffiliationsByIDs(ids []uint) (map[uint]*Affiliation, error) {
	if len(ids) == 0 {
		return map[uint]*Affiliation{}, nil
	}
	var affiliations []Affiliation
	if err := r.db.Where("id IN ?", ids).Find(&affiliations).Error; err != nil {
		return nil, err
	}
	result := make(map[uint]*Affiliation, len(affiliations))
	for i := range affiliations {
		result[affiliations[i].ID] = &affiliations[i]
	}
	return result, nil
}

func (r *Repository) FindAffiliationByID(id uint) (*Affiliation, error) {
	var affiliation Affiliation
	if err := r.db.First(&affiliation, id).Error; err != nil {
		return nil, err
	}
	return &affiliation, nil
}

func (r *Repository) FindUniversitiesByIDs(ids []uint) (map[uint]*University, error) {
	if len(ids) == 0 {
		return map[uint]*University{}, nil
	}
	var universities []University
	if err := r.db.Where("id IN ?", ids).Find(&universities).Error; err != nil {
		return nil, err
	}
	result := make(map[uint]*University, len(universities))
	for i := range universities {
		result[universities[i].ID] = &universities[i]
	}
	return result, nil
}

func (r *Repository) FindUniversityByID(id uint) (*University, error) {
	var university University
	if err := r.db.First(&university, id).Error; err != nil {
		return nil, err
	}
	return &university, nil
}

func (r *Repository) FindCourseMappings(courseID uint) ([]CollegeUniversityCourse, error) {
	var mappings []CollegeUniversityCourse
	err := r.db.
		Where("course_id = ?", courseID).
		Order("college_id asc").
		Find(&mappings).Error
	return mappings, err
}

func (r *Repository) UpsertCollegeUniversityCourse(m *CollegeUniversityCourse) error {
	return r.db.Where("college_id = ? AND university_id = ? AND course_id = ?", m.CollegeID, m.UniversityID, m.CourseID).
		Assign(m).
		FirstOrCreate(m).Error
}

func (r *Repository) FindCollegesByIDs(ids []uint) ([]College, error) {
	var colleges []College
	if len(ids) == 0 {
		return colleges, nil
	}
	err := r.db.
		Where("id IN ?", ids).
		Order("rating desc").
		Find(&colleges).Error
	return colleges, err
}

// newsCategoryAliases maps a filter label to the stored values it covers. Keep in
// step with mapNewsToUiCategory in the frontend's NewsTab.
var newsCategoryAliases = map[string][]string{
	"admission":    {"admission", "academic", "academics"},
	"scholarship":  {"scholarship"},
	"exams":        {"exam", "exams", "tech"},
	"news":         {"news", "announcement", "announcements"},
	"notice":       {"notice", "policy", "press-release", "update"},
	"events":       {"event", "events", "sports"},
	"achievements": {"achievement", "achievements"},
}

func (r *Repository) FindNewsFiltered(page, limit int, category, search, sort string, universityID *uint) ([]News, int64, error) {
	var err error

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	offset := (page - 1) * limit

	query := r.db.Model(&News{}).Where("published = true")

	if category != "" {
		key := strings.ToLower(category)
		if key == "others" {
			var known []string
			for _, values := range newsCategoryAliases {
				known = append(known, values...)
			}
			query = query.Where("LOWER(COALESCE(category, '')) NOT IN ?", known)
		} else if values, ok := newsCategoryAliases[key]; ok {
			query = query.Where("LOWER(category) IN ?", values)
		} else {
			query = query.Where("LOWER(category) = ?", key)
		}
	}
	if search != "" {
		query = query.Where("title ILIKE ? OR excerpt ILIKE ?", "%"+search+"%", "%"+search+"%")
	}
	if universityID != nil {
		query = query.Where("university_id = ?", *universityID)
	}

	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// id breaks ties so a row cannot repeat or vanish between pages.
	orderClause := "created_at desc, id desc"
	if sort == "oldest" {
		orderClause = "created_at asc, id asc"
	} else if sort == "popular" {
		orderClause = "view_count desc"
	}

	var news []News
	err = query.Order(orderClause).Offset(offset).Limit(limit).Find(&news).Error
	return news, total, err
}

type NewsFilterCounts struct {
	CategoryCounts map[string]int64 `json:"category_counts"`
	Total          int64            `json:"total"`
}

func (r *Repository) GetNewsFilterCounts() (*NewsFilterCounts, error) {
	counts := &NewsFilterCounts{
		CategoryCounts: make(map[string]int64),
	}

	var results []struct {
		Category string
		Count    int64
	}

	r.db.Model(&News{}).
		Where("published = true").
		Select("category, COUNT(*) as count").
		Group("category").
		Scan(&results)

	for _, res := range results {
		counts.CategoryCounts[res.Category] = res.Count
	}

	r.db.Model(&News{}).Where("published = true").Count(&counts.Total)

	return counts, nil
}

func (r *Repository) FindNewsByID(id string) (*News, error) {
	var news News
	err := r.db.Where("published = true").First(&news, id).Error
	if err != nil {
		return nil, err
	}
	return &news, nil
}

func (r *Repository) FindNewsBySlug(slug string) (*News, error) {
	var news News
	err := r.db.Where("slug = ? AND published = true", slug).First(&news).Error
	return &news, err
}

func (r *Repository) IncrementNewsShares(news *News) error {
	return r.db.Model(news).Update("shares", news.Shares+1).Error
}

func (r *Repository) FindEvents() ([]Event, error) {
	var events []Event
	err := r.db.Where("end_date IS NULL OR end_date > ?", time.Now()).Order("date asc").Find(&events).Error
	return events, err
}

func (r *Repository) FindEventsFiltered(page, limit int, category, search, sort, featuredStr string, universityID *uint) ([]Event, int64, error) {
	var events []Event
	var err error

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	offset := (page - 1) * limit

	query := r.db.Model(&Event{}).Where("end_date IS NULL OR end_date > ?", time.Now())

	if category != "" {
		query = query.Where("category = ?", category)
	}
	if search != "" {
		query = query.Where("title ILIKE ? OR description ILIKE ?", "%"+search+"%", "%"+search+"%")
	}
	if featuredStr != "" {
		featured := featuredStr == "true"
		query = query.Where("featured = ?", featured)
	}
	if universityID != nil {
		query = query.Where("university_id = ?", *universityID)
	}

	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	orderClause := "date asc"
	if sort == "oldest" {
		orderClause = "date desc"
	} else if sort == "popular" {
		orderClause = "interested_count desc"
	}

	err = query.Order(orderClause).Offset(offset).Limit(limit).Find(&events).Error
	return events, total, err
}

func (r *Repository) FindAllEvents(page, limit int, universityID *uint, hasUniversity bool) ([]Event, int64, error) {
	var events []Event
	var total int64

	query := r.db.Model(&Event{})
	if hasUniversity {
		query = query.Where("university_id > 0")
	}
	if universityID != nil {
		query = query.Where("university_id = ?", *universityID)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := query.Order("created_at desc").Offset(offset).Limit(limit).Find(&events).Error; err != nil {
		return nil, 0, err
	}

	return events, total, nil
}

func (r *Repository) CreateEvent(event *Event) error {
	return r.db.Create(event).Error
}

func (r *Repository) UpdateEvent(id string, updates map[string]interface{}) (*Event, error) {
	var event Event
	if err := r.db.First(&event, id).Error; err != nil {
		return nil, err
	}

	if err := r.db.Model(&event).Updates(updates).Error; err != nil {
		return nil, err
	}

	return &event, nil
}

func (r *Repository) DeleteEvent(id string) error {
	result := r.db.Delete(&Event{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) ToggleEventFeatured(id string) (*Event, error) {
	var event Event
	if err := r.db.First(&event, id).Error; err != nil {
		return nil, err
	}

	newFeatured := !event.Featured
	if err := r.db.Model(&event).Update("featured", newFeatured).Error; err != nil {
		return nil, err
	}

	event.Featured = newFeatured
	return &event, nil
}

type EventFilterCounts struct {
	CategoryCounts map[string]int64 `json:"category_counts"`
	Total          int64            `json:"total"`
}

func (r *Repository) GetEventFilterCounts() (*EventFilterCounts, error) {
	counts := &EventFilterCounts{
		CategoryCounts: make(map[string]int64),
	}

	var results []struct {
		Category string
		Count    int64
	}

	r.db.Model(&Event{}).
		Select("category, COUNT(*) as count").
		Group("category").
		Scan(&results)

	for _, res := range results {
		counts.CategoryCounts[res.Category] = res.Count
	}

	r.db.Model(&Event{}).Count(&counts.Total)

	return counts, nil
}

func (r *Repository) FindEventByID(id string) (*Event, error) {
	var event Event
	err := r.db.First(&event, id).Error
	if err != nil {
		return nil, err
	}
	return &event, nil
}

func (r *Repository) FindEventBySlug(slug string) (*Event, error) {
	var event Event
	err := r.db.Where("slug = ?", slug).First(&event).Error
	return &event, err
}

func (r *Repository) FindBlogs(page, limit int, category, search, sort, tags string) ([]Blog, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	offset := (page - 1) * limit

	query := r.db.Model(&Blog{}).Where("published = ?", true)

	if category != "" {
		query = query.Where("category = ?", category)
	}
	if search != "" {
		query = query.Where("title ILIKE ? OR excerpt ILIKE ?", "%"+search+"%", "%"+search+"%")
	}
	if tags != "" {
		query = query.Where("tags && ?", []string{tags})
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var blogs []Blog
	orderClause := getBlogSortOrder(sort)
	err := query.Order(orderClause).Offset(offset).Limit(limit).Find(&blogs).Error
	return blogs, total, err
}

func getBlogSortOrder(sort string) string {
	switch sort {
	case "oldest":
		return "featured desc, created_at asc"
	case "popular":
		return "featured desc, views desc"
	case "title":
		return "featured desc, title asc"
	default: // newest
		return "featured desc, created_at desc"
	}
}

func (r *Repository) FindBlogByID(id string) (*Blog, error) {
	var blog Blog
	err := r.db.Where("published = ?", true).First(&blog, id).Error
	if err != nil {
		return nil, err
	}
	return &blog, nil
}

func (r *Repository) FindBlogBySlug(slug string) (*Blog, error) {
	var blog Blog
	err := r.db.Where("slug = ? AND published = ?", slug, true).First(&blog).Error
	if err != nil {
		return nil, err
	}
	return &blog, nil
}

func (r *Repository) IncrementBlogViews(blog *Blog) error {
	return r.db.Model(blog).Update("views", blog.Views+1).Error
}

func (r *Repository) IncrementBlogShares(blog *Blog) error {
	return r.db.Model(blog).Update("shares", blog.Shares+1).Error
}

func (r *Repository) FindRelatedBlogs(excludeID uint, category string, limit int) ([]Blog, error) {
	var blogs []Blog
	err := r.db.
		Where("published = ? AND id <> ? AND category = ?", true, excludeID, category).
		Order("created_at desc").
		Limit(limit).
		Find(&blogs).Error
	return blogs, err
}

// ─── Admin CRUD ──────────────────────────────────────────────────────────────

func (r *Repository) FindAllBlogsAdmin(page, limit int, category, search, sort string) ([]Blog, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	offset := (page - 1) * limit

	query := r.db.Model(&Blog{})

	if category != "" {
		query = query.Where("category = ?", category)
	}
	if search != "" {
		query = query.Where("title ILIKE ? OR excerpt ILIKE ?", "%"+search+"%", "%"+search+"%")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var blogs []Blog
	orderClause := getBlogSortOrder(sort)
	err := query.Order(orderClause).Offset(offset).Limit(limit).Find(&blogs).Error
	return blogs, total, err
}

// BlogFilterCounts returns count of blogs by category
type BlogFilterCounts struct {
	CategoryCounts map[string]int64 `json:"category_counts"`
	Total          int64            `json:"total"`
}

func (r *Repository) GetBlogFilterCounts() (*BlogFilterCounts, error) {
	var counts BlogFilterCounts
	counts.CategoryCounts = make(map[string]int64)

	var results []struct {
		Category string
		Count    int64
	}

	err := r.db.Model(&Blog{}).Where("published = ?", true).
		Select("category, COUNT(*) as count").
		Group("category").
		Find(&results).Error
	if err != nil {
		return nil, err
	}

	var total int64
	r.db.Model(&Blog{}).Where("published = ?", true).Count(&total)
	counts.Total = total

	for _, r := range results {
		counts.CategoryCounts[r.Category] = r.Count
	}

	return &counts, nil
}
func (r *Repository) FindBlogByIDAdmin(id string) (*Blog, error) {
	var blog Blog
	err := r.db.First(&blog, id).Error
	if err != nil {
		return nil, err
	}
	return &blog, nil
}
func (r *Repository) CreateBlog(blog *Blog) error {
	return r.db.Create(blog).Error
}

func (r *Repository) UpdateBlog(blog *Blog) error {
	return r.db.Save(blog).Error
}

func (r *Repository) DeleteBlog(id uint) error {
	return r.db.Delete(&Blog{}, id).Error
}

func (r *Repository) CreateBlogComment(comment *BlogComment) error {
	return r.db.Create(comment).Error
}

func (r *Repository) GetBlogComments(blogID uint) ([]BlogComment, error) {
	var comments []BlogComment
	err := r.db.Where("blog_id = ?", blogID).Order("created_at desc").Find(&comments).Error
	return comments, err
}

func (r *Repository) IncrementCommentLikes(id uint) error {
	return r.db.Model(&BlogComment{}).Where("id = ?", id).Update("likes", gorm.Expr("likes + ?", 1)).Error
}

// ─── Admin News CRUD ─────────────────────────────────────────────────────────

func (r *Repository) FindAllNewsAdmin(page, limit int, category, search string, universityID *uint, hasUniversity bool) ([]News, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	offset := (page - 1) * limit

	query := r.db.Model(&News{})

	if category != "" {
		query = query.Where("category = ?", category)
	}
	if search != "" {
		query = query.Where("title ILIKE ? OR excerpt ILIKE ?", "%"+search+"%", "%"+search+"%")
	}
	if hasUniversity {
		query = query.Where("university_id > 0")
	}
	if universityID != nil {
		query = query.Where("university_id = ?", *universityID)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var news []News
	err := query.Order("created_at desc").Offset(offset).Limit(limit).Find(&news).Error
	return news, total, err
}

func (r *Repository) CreateNews(news *News) error {
	draft := !news.Published
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(news).Error; err != nil {
			return err
		}
		if !draft {
			return nil
		}
		// GORM drops false on insert, so the column's default:true wins.
		news.Published = false
		return tx.Model(news).Update("published", false).Error
	})
}

func (r *Repository) FindNewsByIDAdmin(id string) (*News, error) {
	var news News
	err := r.db.First(&news, id).Error
	if err != nil {
		return nil, err
	}
	return &news, nil
}

func (r *Repository) UpdateNews(news *News) error {
	return r.db.Save(news).Error
}

func (r *Repository) DeleteNews(id string) error {
	result := r.db.Delete(&News{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

type InstitutionEntranceEntry struct {
	ID                  uint   `json:"id"`
	Title               string `json:"title"`
	Description         string `json:"description"`
	Date                string `json:"date"`
	HeroBanner          string `json:"hero_banner"`
	Status              string `json:"status"`
	Fee                 string `json:"application_fee"`
	InstitutionName     string `json:"institution_name"`
	InstitutionLogo     string `json:"institution_logo"`
	InstitutionLocation string `gorm:"column:institution_location" json:"institution_location"`
	InstitutionProvince string `gorm:"column:institution_province" json:"institution_province"`
	InstitutionWebsite  string `gorm:"column:institution_website" json:"institution_website"`
	InstitutionEmail    string `json:"institution_email"`
	InstitutionPhone    string `json:"institution_phone"`
	Email               string `json:"email"`
	ContactNumber       string `json:"contact_number"`
	SocialLinks         []byte `gorm:"column:social_links" json:"social_links"`
	OverviewDetails     []byte `gorm:"column:overview_details" json:"overview_details"`
	ExamDateSchedules   []byte `gorm:"column:exam_date_schedules" json:"exam_date_schedules"`
	ApplicationLink     string `json:"application_link"`
	NoticeFile          string `json:"notice_file"`
	EligibilityList     []byte `gorm:"column:eligibility_list" json:"eligibility_list"`
	ApplicationSteps    []byte `gorm:"column:application_steps" json:"application_steps"`
	ExamPattern         []byte `gorm:"column:exam_pattern" json:"exam_pattern"`
	SubjectMarks        []byte `gorm:"column:subject_marks" json:"subject_marks"`
	ModelSets           []byte `gorm:"column:model_sets" json:"model_sets"`
	UpcomingDates       []byte `gorm:"column:upcoming_dates" json:"upcoming_dates"`
	ContactPersons      []byte `gorm:"column:contact_persons" json:"contact_persons"`
	Faqs                []byte `gorm:"column:faqs" json:"faqs"`
	InstitutionLink     string `gorm:"column:institution_link" json:"institution_link"`
	ExaminationSchedule []byte `gorm:"column:examination_schedule" json:"examination_schedule"`
	ProgramsOffered     []byte `gorm:"column:programs_offered" json:"programs_offered"`
	RequiredDocuments   []byte `gorm:"column:required_documents" json:"required_documents"`
	EmbeddedMap         string `gorm:"column:embedded_map" json:"embedded_map"`
	Affiliation         string `gorm:"column:affiliation" json:"affiliation"`
	ExamMode            string `gorm:"column:exam_mode" json:"exam_mode"`
	ExamScope           string `gorm:"column:exam_scope" json:"exam_scope"`
}

func (r *Repository) GetAllExamEntries(search, level, stream, status string) ([]Exam, error) {
	var exams []Exam
	query := r.db.Model(&Exam{})
	if search != "" {
		query = query.Where("title ILIKE ? OR university ILIKE ?", "%"+search+"%", "%"+search+"%")
	}
	if level != "" {
		query = query.Where("level = ?", level)
	}
	if stream != "" {
		query = query.Where("stream = ?", stream)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	err := query.Order("created_at DESC").Find(&exams).Error
	return exams, err
}

func (r *Repository) GetPublishedInstitutionEntrances(search string) ([]InstitutionEntranceEntry, error) {
	var entries []InstitutionEntranceEntry
	query := r.db.Table("institution_entrances").
		Select(`institution_entrances.id, institution_entrances.title, institution_entrances.description, 
			institution_entrances.date, institution_entrances.hero_banner, institution_entrances.status,
			institution_entrances.application_fee as fee, institution_entrances.overview_details,
			institution_entrances.exam_date_schedules, institution_entrances.application_link,
			institution_entrances.notice_file, institution_entrances.email, institution_entrances.contact_number,
			institution_entrances.social_links,
			institution_entrances.eligibility_list, institution_entrances.application_steps,
			institution_entrances.exam_pattern, institution_entrances.subject_marks,
			institution_entrances.model_sets, institution_entrances.upcoming_dates,
			institution_entrances.contact_persons, institution_entrances.faqs,
			institution_entrances.examination_schedule, institution_entrances.programs_offered,
			institution_entrances.required_documents, institution_entrances.embedded_map,
			institution_entrances.institution_name, institution_entrances.institution_location,
			institution_entrances.institution_link,
			institution_entrances.institution_affiliation as affiliation,
			institution_entrances.exam_mode,
			institution_entrances.exam_scope,
			COALESCE(NULLIF(institution_entrances.institution_logo, ''), iu.logo_url) as institution_logo, iu.district as institution_location,
			iu.province as institution_province, iu.website_url as institution_website,
			iu.contact_email as institution_phone`).
		Joins("LEFT JOIN institution_users iu ON iu.id = institution_entrances.institution_id").
		Where("institution_entrances.status = ? AND institution_entrances.deleted_at IS NULL", "published")
	if search != "" {
		query = query.Where("institution_entrances.title ILIKE ?", "%"+search+"%")
	}
	err := query.Order("institution_entrances.created_at DESC").Find(&entries).Error
	return entries, err
}

func (r *Repository) GetEntranceFilterCounts() (FilterCounts, error) {
	var levels []string
	var streams []string
	var statuses []string

	r.db.Model(&Exam{}).Distinct("level").Pluck("level", &levels)
	r.db.Model(&Exam{}).Distinct("stream").Pluck("stream", &streams)
	r.db.Model(&Exam{}).Distinct("status").Pluck("status", &statuses)

	return FilterCounts{
		Levels:  levels,
		Streams: streams,
		Status:  statuses,
	}, nil
}

func (r *Repository) GetPublicEntranceByID(id string) (*Exam, error) {
	var exam Exam
	err := r.db.Where("id = ? OR slug = ?", id, id).First(&exam).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &exam, nil
}

func (r *Repository) GetInstitutionEntranceByID(id string) (*InstitutionEntranceEntry, error) {
	var entry InstitutionEntranceEntry
	err := r.db.Table("institution_entrances").
		Select(`institution_entrances.id, institution_entrances.title, institution_entrances.description, 
			institution_entrances.date, institution_entrances.hero_banner, institution_entrances.status,
			institution_entrances.application_fee as fee, institution_entrances.overview_details,
			institution_entrances.exam_date_schedules, institution_entrances.application_link,
			institution_entrances.notice_file, institution_entrances.email, institution_entrances.contact_number,
			institution_entrances.social_links,
			institution_entrances.eligibility_list, institution_entrances.application_steps,
			institution_entrances.exam_pattern, institution_entrances.subject_marks,
			institution_entrances.model_sets, institution_entrances.upcoming_dates,
			institution_entrances.contact_persons, institution_entrances.faqs,
			institution_entrances.examination_schedule, institution_entrances.programs_offered,
			institution_entrances.required_documents, institution_entrances.embedded_map,
			institution_entrances.institution_name, institution_entrances.institution_location,
			institution_entrances.institution_link,
			institution_entrances.institution_affiliation as affiliation,
			institution_entrances.exam_mode,
			institution_entrances.exam_scope,
			COALESCE(NULLIF(institution_entrances.institution_logo, ''), iu.logo_url) as institution_logo, iu.district as institution_location,
			iu.province as institution_province, iu.website_url as institution_website,
			iu.contact_email as institution_email, iu.contact_phone as institution_phone`).
		Joins("LEFT JOIN institution_users iu ON iu.id = institution_entrances.institution_id").
		Where("institution_entrances.id = ? AND institution_entrances.status = ? AND institution_entrances.deleted_at IS NULL", id, "published").
		First(&entry).Error
	if err != nil {
		return nil, err
	}
	return &entry, nil
}
