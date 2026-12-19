package studentdashboard

import (
	"strings"
	"time"

	"studsphere/backend/internal/admission"
	"studsphere/backend/internal/auth"
	"studsphere/backend/internal/scholarship"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) GetCalendarEventByID(eventID uint, userID uint) (*CalendarEvent, error) {
	var event CalendarEvent
	if err := r.db.Where("id = ? AND user_id = ?", eventID, userID).First(&event).Error; err != nil {
		return nil, err
	}
	return &event, nil
}

func (r *Repository) CreateCalendarEvent(event *CalendarEvent) error {
	return r.db.Create(event).Error
}

func (r *Repository) UpdateCalendarEvent(event *CalendarEvent, updates map[string]interface{}) error {
	return r.db.Model(event).Updates(updates).Error
}

func (r *Repository) DeleteCalendarEvent(eventID uint, userID uint) error {
	result := r.db.Where("id = ? AND user_id = ?", eventID, userID).Delete(&CalendarEvent{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) GetInvites(userID uint, page, limit int) ([]SphereInvite, int64, error) {
	var total int64
	if err := r.db.Model(&SphereInvite{}).Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var invites []SphereInvite
	offset := (page - 1) * limit
	if err := r.db.Where("user_id = ?", userID).
		Order("created_at desc").Offset(offset).Limit(limit).Find(&invites).Error; err != nil {
		return nil, 0, err
	}

	return invites, total, nil
}

func (r *Repository) GetInviteByID(inviteID uint, userID uint) (*SphereInvite, error) {
	var invite SphereInvite
	if err := r.db.Where("id = ? AND user_id = ?", inviteID, userID).First(&invite).Error; err != nil {
		return nil, err
	}
	return &invite, nil
}

// ApprovedInstitutionUserID resolves the institution account that claimed the
// college (D-Q13: silent when none exists). institution_users is owned by the
// institution module; accessed via raw SQL to avoid an import cycle.
func (r *Repository) ApprovedInstitutionUserID(collegeID uint) (uint, error) {
	var id uint
	err := r.db.Raw(
		`SELECT id FROM institution_users WHERE college_id = ? AND status = 'approved' AND deleted_at IS NULL LIMIT 1`,
		collegeID,
	).Scan(&id).Error
	return id, err
}

// ApprovedInstitutionUserByID resolves an approved institution account by its
// exact institution_users.id. sphere_invites.institution_id has no backend
// creation site, so its semantics stay data-dependent: some rows store the
// institution account id directly, others a college id.
func (r *Repository) ApprovedInstitutionUserByID(institutionID uint) (uint, error) {
	var id uint
	err := r.db.Raw(
		`SELECT id FROM institution_users WHERE id = ? AND status = 'approved' AND deleted_at IS NULL LIMIT 1`,
		institutionID,
	).Scan(&id).Error
	return id, err
}

// CollegeNameByID / ScholarshipNameByID resolve bookmark display names.
// The colleges/scholarships tables are owned by other modules; accessed via
// raw SQL to avoid an import cycle. "" when the row is missing or deleted.
func (r *Repository) CollegeNameByID(collegeID uint) (string, error) {
	var name string
	err := r.db.Raw(
		`SELECT name FROM colleges WHERE id = ? AND deleted_at IS NULL LIMIT 1`,
		collegeID,
	).Scan(&name).Error
	return name, err
}

func (r *Repository) ScholarshipNameByID(scholarshipID uint) (string, error) {
	var title string
	err := r.db.Raw(
		`SELECT title FROM scholarships WHERE id = ? AND deleted_at IS NULL LIMIT 1`,
		scholarshipID,
	).Scan(&title).Error
	return title, err
}

// UserNameByID resolves a display name from the users table (owned by the
// auth module; accessed via raw SQL to avoid an import cycle).
func (r *Repository) UserNameByID(userID uint) (string, error) {
	var row struct{ FirstName, LastName string }
	err := r.db.Raw(
		`SELECT first_name, last_name FROM users WHERE id = ? AND deleted_at IS NULL LIMIT 1`,
		userID,
	).Scan(&row).Error
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.Join([]string{row.FirstName, row.LastName}, " ")), nil
}

func (r *Repository) UpdateInviteStatus(invite *SphereInvite, status string) error {
	return r.db.Model(invite).Update("status", status).Error
}

func (r *Repository) GetBookmarks(userID uint, page, limit int) ([]Bookmark, int64, error) {
	var total int64
	if err := r.db.Model(&Bookmark{}).Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var bookmarks []Bookmark
	offset := (page - 1) * limit
	if err := r.db.Where("user_id = ?", userID).
		Order("created_at desc").Offset(offset).Limit(limit).Find(&bookmarks).Error; err != nil {
		return nil, 0, err
	}

	return bookmarks, total, nil
}

func (r *Repository) BookmarkExists(userID, itemID uint, itemType string) bool {
	var existing Bookmark
	return r.db.Where("user_id = ? AND item_id = ? AND item_type = ?", userID, itemID, itemType).
		First(&existing).Error == nil
}

func (r *Repository) CreateBookmark(bookmark *Bookmark) error {
	return r.db.Create(bookmark).Error
}

func (r *Repository) DeleteBookmark(bookmarkID uint, userID uint) error {
	result := r.db.Where("id = ? AND user_id = ?", bookmarkID, userID).Delete(&Bookmark{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) GetBookmarksByType(userID uint, itemType string) ([]Bookmark, error) {
	var bookmarks []Bookmark
	if err := r.db.Where("user_id = ? AND item_type = ?", userID, itemType).
		Order("created_at desc").Find(&bookmarks).Error; err != nil {
		return nil, err
	}
	return bookmarks, nil
}

func (r *Repository) CountAdmissions(userID uint) (int64, error) {
	var count int64
	err := r.db.Model(&admission.Admission{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func (r *Repository) CountSavedColleges(userID uint) (int64, error) {
	var count int64
	err := r.db.Model(&Bookmark{}).Where("user_id = ? AND item_type = ?", userID, "college").Count(&count).Error
	return count, err
}

func (r *Repository) CountScholarshipApplications(userID uint) (int64, error) {
	var count int64
	err := r.db.Model(&scholarship.ScholarshipApplication{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func (r *Repository) GetUserByID(userID uint) (*auth.User, error) {
	var user auth.User
	err := r.db.First(&user, userID).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) GetRecentAdmissions(userID uint, limit int) ([]admission.Admission, error) {
	var admissions []admission.Admission
	if err := r.db.Where("user_id = ?", userID).
		Preload("College").
		Order("created_at desc").Limit(limit).Find(&admissions).Error; err != nil {
		return nil, err
	}
	return admissions, nil
}

func (r *Repository) CountBookmarksByType(userID uint, itemType string) (int64, error) {
	var count int64
	err := r.db.Model(&Bookmark{}).Where("user_id = ? AND item_type = ?", userID, itemType).Count(&count).Error
	return count, err
}

func (r *Repository) CountActiveInvites(userID uint) (int64, error) {
	var count int64
	err := r.db.Model(&SphereInvite{}).Where("user_id = ? AND status = ?", userID, "pending").Count(&count).Error
	return count, err
}

func (r *Repository) CountUnreadMessages(userID uint) (int64, error) {
	var count int64
	err := r.db.Table("conversation_participants").
		Where("participant_type = ? AND participant_id = ?", "student", userID).
		Select("COALESCE(SUM(unread_count), 0)").Scan(&count).Error
	return count, err
}

func (r *Repository) CountUpcomingEvents(userID uint) (int64, error) {
	var count int64
	err := r.db.Model(&CalendarEvent{}).Where("user_id = ? AND start_date > ?", userID, time.Now()).Count(&count).Error
	return count, err
}

func (r *Repository) CountEducationEntries(userID uint) (int64, error) {
	var count int64
	err := r.db.Table("education_entries").Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func (r *Repository) GetUserAdmissions(userID uint, page, limit int) ([]admission.Admission, int64, error) {
	var total int64
	if err := r.db.Model(&admission.Admission{}).Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var admissions []admission.Admission
	offset := (page - 1) * limit
	if err := r.db.Where("user_id = ?", userID).
		Preload("College").
		Order("created_at desc").Offset(offset).Limit(limit).Find(&admissions).Error; err != nil {
		return nil, 0, err
	}

	return admissions, total, nil
}

type User struct {
	FirstName string
	LastName  string
}

// ListCalendarEvents returns a student's events that overlap [from, to), oldest first.
func (r *Repository) ListCalendarEvents(userID uint, from, to time.Time, limit int) ([]CalendarEvent, error) {
	var events []CalendarEvent
	err := r.db.Where("user_id = ? AND start_date < ? AND (end_date >= ? OR start_date >= ?)", userID, to, from, from).
		Order("start_date asc, id asc").Limit(limit).Find(&events).Error
	return events, err
}

func (r *Repository) SaveCalendarEvent(event *CalendarEvent) error {
	return r.db.Save(event).Error
}

// RemindersNotYetSent are events with a reminder set that has not been sent,
// that start after `since`.
func (r *Repository) RemindersNotYetSent(since time.Time) ([]CalendarEvent, error) {
	var events []CalendarEvent
	err := r.db.Where("reminder_minutes > 0 AND reminded_at IS NULL AND done = ? AND start_date > ?", false, since).
		Order("start_date asc").Limit(500).Find(&events).Error
	return events, err
}

// ClaimReminder marks a reminder as sent and reports whether this caller won it.
func (r *Repository) ClaimReminder(id uint, at time.Time) (bool, error) {
	res := r.db.Model(&CalendarEvent{}).Where("id = ? AND reminded_at IS NULL", id).Update("reminded_at", at)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) ReleaseReminder(id uint) error {
	return r.db.Model(&CalendarEvent{}).Where("id = ?", id).Update("reminded_at", nil).Error
}
