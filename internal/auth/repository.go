package auth

import (
	"errors"
	"sort"
	"strings"
	"time"

	"studsphere/backend/internal/college"
	"studsphere/backend/internal/institution"

	"studsphere/backend/internal/studentprefs"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) FindUserByEmail(email string) (*User, error) {
	var user User
	err := r.db.Where("email = ?", email).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// CreateUser inserts a student and guarantees it has a referral code.
//
// The code is assigned HERE rather than at each of the six creation call sites in
// service.go, and this is the one place the argument for a chokepoint is reversed
// relative to profile_award.go. That file explains why hooking SaveUser is wrong:
// the dependency inverts and the chokepoint is incomplete. Both objections are
// about an award that reaches OUT of this module. This one does not — minting a
// code is a property of the users table and needs no other module, so it belongs
// here rather than in six service methods.
//
// Six call sites is also the argument. A signup that could reach the database
// without a code is a signup whose referrer is silently not credited, and it would
// be one of six, so the test that would catch it (a signup on any path) is not a
// test anybody would think to write.
//
// A failure to mint a code FAILS the insert. That is deliberate and it is the one
// place in the referral flow where an error is propagated rather than logged: a
// student with no code cannot share an invite link at all, so a silent failure here
// produces an account that is permanently un-referrable and there is no later
// event to heal it. Compare applyAttribution, which cannot fail the signup because
// a referral is a bonus and an account is not.
func (r *Repository) CreateUser(user *User) error {
	if err := r.db.Create(user).Error; err != nil {
		return err
	}
	code, err := ensureReferralCode(r.db, user.ID)
	if err != nil {
		return err
	}
	user.ReferralCode = code
	return nil
}

func (r *Repository) CountOtherUsersWithImage(userID uint, url string) (int64, error) {
	var n int64
	err := r.db.Model(&User{}).Where("id <> ? AND image_url = ?", userID, url).Count(&n).Error
	return n, err
}

func (r *Repository) SaveUser(user *User) error {
	return r.db.Save(user).Error
}

func (r *Repository) FindUserByID(id uint) (*User, error) {
	var user User
	err := r.db.First(&user, id).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) UpdatePreferences(user *User, prefs *Preferences) error {
	user.Preferences = prefs
	return studentprefs.Save(r.db, user.ID, prefs)
}

func (r *Repository) FindInstitutionUserByEmail(email string) (*InstitutionUser, error) {
	var user InstitutionUser
	err := r.db.Where("email = ?", email).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) FindInstitutionUserByRegistrationNumber(reg string) (*InstitutionUser, error) {
	var user InstitutionUser
	err := r.db.Where("registration_number = ?", reg).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) FindClaimedInstitutionByCollegeID(collegeID uint) (*InstitutionUser, error) {
	var user InstitutionUser
	err := r.db.Where("college_id = ? AND claimed = ?", collegeID, true).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) CreateInstitutionUser(user *InstitutionUser) error {
	return r.db.Create(user).Error
}

func (r *Repository) CreateInstitutionSettings(settings *institution.InstitutionSettings) error {
	return r.db.Create(settings).Error
}

func (r *Repository) FindInstitutionUserByID(id uint) (*InstitutionUser, error) {
	var user InstitutionUser
	err := r.db.First(&user, id).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) UpdateInstitutionUser(user *InstitutionUser) error {
	return r.db.Save(user).Error
}

func (r *Repository) FindScholarshipProviderUserByEmail(email string) (*ScholarshipProviderUser, error) {
	var user ScholarshipProviderUser
	err := r.db.Where("email = ?", email).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) FindScholarshipProviderUserByRegistrationNumber(reg string) (*ScholarshipProviderUser, error) {
	var user ScholarshipProviderUser
	err := r.db.Where("registration_number = ?", reg).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) CreateScholarshipProviderUser(user *ScholarshipProviderUser) error {
	return r.db.Create(user).Error
}

func (r *Repository) FindScholarshipProviderUserByID(id uint) (*ScholarshipProviderUser, error) {
	var user ScholarshipProviderUser
	err := r.db.First(&user, id).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) FindInstitutionUserByEmailOrGoogleID(email, googleID string) (*InstitutionUser, error) {
	var user InstitutionUser
	err := r.db.Where("email = ? OR google_id = ?", email, googleID).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) FindScholarshipProviderUserByEmailOrGoogleID(email, googleID string) (*ScholarshipProviderUser, error) {
	var user ScholarshipProviderUser
	err := r.db.Where("email = ? OR google_id = ?", email, googleID).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) FindScholarshipProvidersByStatus(status string) ([]ScholarshipProviderUser, error) {
	var users []ScholarshipProviderUser
	err := r.db.Where("status = ?", status).Find(&users).Error
	if err != nil {
		return nil, err
	}
	return users, nil
}

func (r *Repository) UpdateScholarshipProviderUser(user *ScholarshipProviderUser) error {
	return r.db.Save(user).Error
}

func (r *Repository) DeleteScholarshipProviderUser(id uint) error {
	result := r.db.Unscoped().Delete(&ScholarshipProviderUser{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("provider not found")
	}
	return nil
}

func (r *Repository) FindInstitutionUsersByStatus(status string) ([]InstitutionUser, error) {
	var users []InstitutionUser
	err := r.db.Preload("Subscription").Where("status = ?", status).Find(&users).Error
	if err != nil {
		return nil, err
	}
	return users, nil
}

func (r *Repository) FindInstitutionUsersFiltered(status string, filter InstitutionFilter) ([]InstitutionUser, map[string]int64, error) {
	baseQuery := r.db.Table("institution_users")
	if status != "" {
		baseQuery = baseQuery.Where("institution_users.status = ?", status)
	}

	if filter.Search != "" {
		s := "%" + filter.Search + "%"
		baseQuery = baseQuery.Where("institution_users.institution_name ILIKE ? OR institution_users.registration_number ILIKE ?", s, s)
	}
	if filter.Type != "" {
		baseQuery = baseQuery.Where("institution_users.organization_type = ?", filter.Type)
	}
	if filter.Province != "" {
		baseQuery = baseQuery.Where("institution_users.province = ?", filter.Province)
	}
	if filter.Verification == "verified" {
		baseQuery = baseQuery.Where("institution_users.verified = ?", true)
	} else if filter.Verification == "not_verified" {
		baseQuery = baseQuery.Where("institution_users.verified = ?", false)
	}
	if filter.Claim == "claimed" {
		baseQuery = baseQuery.Where("institution_users.claimed = ?", true)
	} else if filter.Claim == "unclaimed" {
		baseQuery = baseQuery.Where("institution_users.claimed = ?", false)
	}
	if filter.Level != "" {
		baseQuery = baseQuery.Where("institution_users.level = ?", filter.Level)
	}
	if filter.PaymentStatus != "" {
		baseQuery = baseQuery.Joins("LEFT JOIN institution_subscriptions ON institution_subscriptions.institution_id = institution_users.id").
			Where("institution_subscriptions.status = ?", filter.PaymentStatus)
	}

	var levelCounts []struct {
		Level string `gorm:"column:level"`
		Count int64  `gorm:"column:count"`
	}
	r.db.Table("institution_users").Select("level, COUNT(*) as count").
		Where("status = ?", status).
		Group("level").Scan(&levelCounts)

	countsMap := map[string]int64{}
	for _, lc := range levelCounts {
		if lc.Level != "" {
			countsMap[lc.Level] = lc.Count
		}
	}

	var users []InstitutionUser
	err := baseQuery.Preload("Subscription").Find(&users).Error
	if err != nil {
		return nil, nil, err
	}

	return users, countsMap, nil
}

func (r *Repository) FindAllInstitutions() ([]InstitutionUser, error) {
	var users []InstitutionUser
	err := r.db.Preload("Subscription").Find(&users).Error
	if err != nil {
		return nil, err
	}
	return users, nil
}

func (r *Repository) FindSubscriptionByInstitutionID(institutionID uint) (*InstitutionSubscription, error) {
	var sub InstitutionSubscription
	err := r.db.Where("institution_id = ?", institutionID).First(&sub).Error
	if err != nil {
		return nil, err
	}
	return &sub, nil
}

func (r *Repository) CreateOrUpdateSubscription(sub *InstitutionSubscription) error {
	var existing InstitutionSubscription
	result := r.db.Where("institution_id = ?", sub.InstitutionID).First(&existing)
	if result.Error != nil {
		return r.db.Create(sub).Error
	}
	sub.ID = existing.ID
	sub.CreatedAt = existing.CreatedAt
	return r.db.Save(sub).Error
}

// DeleteInstitutionUser removes the account together with its events, news,
// blogs, media and uploaded files (logo, banner, card image included).
func (r *Repository) DeleteInstitutionUser(id uint) error {
	var u InstitutionUser
	if err := r.db.Unscoped().First(&u, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("institution not found")
		}
		return err
	}
	if err := r.db.Unscoped().Delete(&InstitutionUser{}, id).Error; err != nil {
		return err
	}
	return institution.PurgeContent(r.db, id, u.LogoURL, u.BannerURL, u.CardImageURL)
}

func (r *Repository) FindEducationEntriesByUserID(userID uint) ([]EducationEntry, error) {
	var entries []EducationEntry
	result := r.db.Where("user_id = ?", userID).Order("created_at desc").Find(&entries)
	return entries, result.Error
}

func (r *Repository) FindEducationEntryByID(id, userID uint) (*EducationEntry, error) {
	var entry EducationEntry
	result := r.db.Where("id = ? AND user_id = ?", id, userID).First(&entry)
	if result.Error != nil {
		return nil, result.Error
	}
	return &entry, nil
}

func (r *Repository) CreateEducationEntry(entry *EducationEntry) error {
	return r.db.Create(entry).Error
}

func (r *Repository) SaveEducationEntry(entry *EducationEntry) error {
	return r.db.Save(entry).Error
}

func (r *Repository) DeleteEducationEntry(id, userID uint) error {
	result := r.db.Where("id = ? AND user_id = ?", id, userID).Delete(&EducationEntry{})
	if result.RowsAffected == 0 {
		return errors.New("not found")
	}
	return result.Error
}

func (r *Repository) FindInstitutionUsersByStatusAndCollegeID(status string, collegeID uint, operators ...string) ([]InstitutionUser, error) {
	var users []InstitutionUser
	op := "="
	if len(operators) > 0 {
		op = operators[0]
	}
	err := r.db.Preload("Subscription").Where("status = ? AND college_id "+op+" ?", status, collegeID).Find(&users).Error
	if err != nil {
		return nil, err
	}
	return users, nil
}

func (r *Repository) UpdateCollegeClaimed(collegeID uint, claimed bool) error {
	return r.db.Table("colleges").Where("id = ?", collegeID).Update("claimed", claimed).Error
}

func (r *Repository) FindCollegeByID(id uint) (*college.College, error) {
	var c college.College
	if err := r.db.First(&c, id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *Repository) CountDashboardStats() (*SuperadminDashboardStats, error) {
	stats := &SuperadminDashboardStats{}

	if err := r.db.Table("users").Where("role = ? AND deleted_at IS NULL", "student").Count(&stats.TotalStudents).Error; err != nil {
		return nil, err
	}
	if err := r.db.Table("institution_users").Where("status = ? AND deleted_at IS NULL", "approved").Count(&stats.TotalInstitutions).Error; err != nil {
		return nil, err
	}
	if err := r.db.Table("scholarship_provider_users").Where("status = ? AND deleted_at IS NULL", "approved").Count(&stats.TotalProviders).Error; err != nil {
		return nil, err
	}
	if err := r.db.Table("institution_users").Where("status = ? AND deleted_at IS NULL", "pending").Count(&stats.PendingInstitutions).Error; err != nil {
		return nil, err
	}
	if err := r.db.Table("scholarship_provider_users").Where("status = ? AND deleted_at IS NULL", "pending").Count(&stats.PendingProviders).Error; err != nil {
		return nil, err
	}

	return stats, nil
}

func (r *Repository) FindAllUsers(search string, page, limit int) ([]User, int64, error) {
	var users []User
	var total int64

	query := r.db.Model(&User{}).Where("role = ? AND deleted_at IS NULL", "student")
	if search != "" {
		like := "%" + search + "%"
		query = query.Where("(first_name ILIKE ? OR last_name ILIKE ? OR email ILIKE ?)", like, like, like)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := query.Order("created_at desc").Offset(offset).Limit(limit).Find(&users).Error; err != nil {
		return nil, 0, err
	}

	return users, total, nil
}

func (r *Repository) UpdateUserStatus(userID uint, status string) error {
	return r.db.Model(&User{}).Where("id = ?", userID).Updates(map[string]any{"status": status, "suspended_until": nil}).Error
}

func (r *Repository) FindUserByIDWithStatus(userID uint) (*User, error) {
	var user User
	if err := r.db.Where("id = ? AND deleted_at IS NULL", userID).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) UpdateInstitutionUserStatus(instID uint, status string) error {
	return r.db.Model(&InstitutionUser{}).Where("id = ?", instID).Update("status", status).Error
}

func (r *Repository) CreateUserSession(session *UserSession) error {
	return r.db.Create(session).Error
}

func (r *Repository) FindUserSessionsByUserID(userID uint) ([]UserSession, error) {
	var sessions []UserSession
	err := r.db.Where("user_id = ?", userID).Order("last_active_at desc").Find(&sessions).Error
	return sessions, err
}

func (r *Repository) FindUserSessionByID(sessionID, userID uint) (*UserSession, error) {
	var session UserSession
	err := r.db.Where("id = ? AND user_id = ?", sessionID, userID).First(&session).Error
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *Repository) DeleteUserSession(sessionID, userID uint) error {
	return r.db.Where("id = ? AND user_id = ?", sessionID, userID).Delete(&UserSession{}).Error
}

func (r *Repository) DeleteUserSessionsExcept(userID uint, excludeSessionID uint) error {
	return r.db.Where("user_id = ? AND id != ?", userID, excludeSessionID).Delete(&UserSession{}).Error
}

func (r *Repository) UpdateUserSessionLastActive(sessionID uint) error {
	return r.db.Model(&UserSession{}).Where("id = ?", sessionID).Update("last_active_at", time.Now()).Error
}

func (r *Repository) CreateProfileDocument(doc *ProfileDocument) error {
	return r.db.Create(doc).Error
}

func (r *Repository) FindProfileDocumentsByUserID(userID uint) ([]ProfileDocument, error) {
	var docs []ProfileDocument
	err := r.db.Where("user_id = ?", userID).Order("created_at desc").Find(&docs).Error
	return docs, err
}

func (r *Repository) FindProfileDocumentByID(docID, userID uint) (*ProfileDocument, error) {
	var doc ProfileDocument
	err := r.db.Where("id = ? AND user_id = ?", docID, userID).First(&doc).Error
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

func (r *Repository) DeleteProfileDocument(docID, userID uint) error {
	return r.db.Where("id = ? AND user_id = ?", docID, userID).Delete(&ProfileDocument{}).Error
}

// DashboardOverview gathers the superadmin landing's lists in one place. It
// reads other modules' tables by name (as CountDashboardStats does) so auth does
// not import them.
func (r *Repository) DashboardOverview() (*DashboardOverview, error) {
	out := &DashboardOverview{
		StudentsByLevel:  []LevelCount{},
		NewestStudents:   []NewStudent{},
		PendingApprovals: []PendingApproval{},
		RecentActivity:   []ActivityEntry{},
	}

	if r.db.Migrator().HasTable("study_resources") {
		if err := r.db.Table("study_resources").
			Where("approval_status = ? AND deleted_at IS NULL", "pending_review").
			Count(&out.PendingResources).Error; err != nil {
			return nil, err
		}
	}

	// A student's level is their most recent education entry.
	const latestLevel = `COALESCE((SELECT e.level FROM education_entries e
		WHERE e.user_id = users.id AND e.deleted_at IS NULL
		ORDER BY e.id DESC LIMIT 1), '')`

	var levelRows []LevelCount
	if err := r.db.Table("users").
		Select(latestLevel+" AS level, COUNT(*) AS count").
		Where("role = ? AND deleted_at IS NULL", "student").
		Group("level").Scan(&levelRows).Error; err != nil {
		return nil, err
	}
	for i := range levelRows {
		if levelRows[i].Level == "" {
			levelRows[i].Level = "Not set"
		}
	}
	sort.Slice(levelRows, func(i, j int) bool {
		if levelRows[i].Count != levelRows[j].Count {
			return levelRows[i].Count > levelRows[j].Count
		}
		return levelRows[i].Level < levelRows[j].Level
	})
	out.StudentsByLevel = append(out.StudentsByLevel, levelRows...)

	var students []struct {
		ID        uint
		FirstName string
		LastName  string
		Email     string
		Status    string
		Level     string
		CreatedAt time.Time
	}
	if err := r.db.Table("users").
		Select("id, first_name, last_name, email, status, created_at, "+latestLevel+" AS level").
		Where("role = ? AND deleted_at IS NULL", "student").
		Order("created_at DESC, id DESC").Limit(6).Scan(&students).Error; err != nil {
		return nil, err
	}
	for _, s := range students {
		out.NewestStudents = append(out.NewestStudents, NewStudent{
			ID: s.ID, Name: strings.TrimSpace(s.FirstName + " " + s.LastName), Email: s.Email,
			Level: s.Level, Status: s.Status, CreatedAt: s.CreatedAt,
		})
	}

	type named struct {
		ID        uint
		Name      string
		Sub       string
		CreatedAt time.Time
	}
	collect := func(kind, table, nameCol, subCol, where string, limit int) ([]PendingApproval, error) {
		var rows []named
		err := r.db.Table(table).
			Select("id, " + nameCol + " AS name, " + subCol + " AS sub, created_at").
			Where(where).Order("created_at DESC").Limit(limit).Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		list := make([]PendingApproval, 0, len(rows))
		for _, row := range rows {
			list = append(list, PendingApproval{Kind: kind, ID: row.ID, Title: row.Name, Sub: row.Sub, CreatedAt: row.CreatedAt})
		}
		return list, nil
	}
	inst, err := collect("institution", "institution_users", "institution_name", "email",
		"status = 'pending' AND deleted_at IS NULL", 5)
	if err != nil {
		return nil, err
	}
	prov, err := collect("provider", "scholarship_provider_users", "provider_name", "email",
		"status = 'pending' AND deleted_at IS NULL", 5)
	if err != nil {
		return nil, err
	}
	var res []PendingApproval
	if r.db.Migrator().HasTable("study_resources") {
		res, err = collect("resource", "study_resources", "title", "resource_type",
			"approval_status = 'pending_review' AND deleted_at IS NULL", 5)
		if err != nil {
			return nil, err
		}
	}
	pending := append(append(inst, prov...), res...)
	sort.Slice(pending, func(i, j int) bool { return pending[i].CreatedAt.After(pending[j].CreatedAt) })
	if len(pending) > 6 {
		pending = pending[:6]
	}
	out.PendingApprovals = append(out.PendingApprovals, pending...)

	// Recent activity: the newest signups and submissions, merged by time.
	var activity []ActivityEntry
	for _, s := range students {
		activity = append(activity, ActivityEntry{
			Kind: "student", Title: "New student", CreatedAt: s.CreatedAt,
			Detail: strings.TrimSpace(s.FirstName + " " + s.LastName),
		})
	}
	for _, p := range inst {
		activity = append(activity, ActivityEntry{Kind: "institution", Title: "Institution registered", Detail: p.Title, CreatedAt: p.CreatedAt})
	}
	for _, p := range prov {
		activity = append(activity, ActivityEntry{Kind: "provider", Title: "Provider registered", Detail: p.Title, CreatedAt: p.CreatedAt})
	}
	for _, p := range res {
		activity = append(activity, ActivityEntry{Kind: "resource", Title: "Resource submitted", Detail: p.Title, CreatedAt: p.CreatedAt})
	}
	sort.Slice(activity, func(i, j int) bool { return activity[i].CreatedAt.After(activity[j].CreatedAt) })
	if len(activity) > 8 {
		activity = activity[:8]
	}
	out.RecentActivity = append(out.RecentActivity, activity...)
	return out, nil
}
