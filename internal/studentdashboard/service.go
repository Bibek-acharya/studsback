package studentdashboard

import (
	"context"
	"errors"
	"time"

	"studsphere/backend/internal/auth"
	"studsphere/backend/internal/notification"
)

type Service struct {
	repo     *Repository
	notifier notification.Notifier
}

func NewService(repo *Repository, notifier notification.Notifier) *Service {
	return &Service{repo: repo, notifier: notifier}
}

func parseTime(s string) (time.Time, error) {
	formats := []string{time.RFC3339, "2006-01-02T15:04:05Z", "2006-01-02"}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, nil
}

func (s *Service) GetCalendarEvents(userID uint) ([]CalendarEvent, error) {
	return s.repo.GetCalendarEvents(userID)
}

func (s *Service) GetCalendarEventByID(eventID, userID uint) (*CalendarEvent, error) {
	return s.repo.GetCalendarEventByID(eventID, userID)
}

func (s *Service) CreateCalendarEvent(userID uint, req CalendarEventRequest) (*CalendarEvent, error) {
	startDate, _ := parseTime(req.StartDate)
	endDate, _ := parseTime(req.EndDate)

	event := &CalendarEvent{
		UserID:      userID,
		Title:       req.Title,
		Description: req.Description,
		StartDate:   startDate,
		EndDate:     endDate,
		Location:    req.Location,
		Link:        req.Link,
		Color:       req.Color,
		Reminder:    req.Reminder,
		Type:        req.Type,
	}

	if err := s.repo.CreateCalendarEvent(event); err != nil {
		return nil, err
	}

	return event, nil
}

func (s *Service) UpdateCalendarEvent(eventID, userID uint, req CalendarEventUpdateRequest) (*CalendarEvent, error) {
	event, err := s.repo.GetCalendarEventByID(eventID, userID)
	if err != nil {
		return nil, err
	}

	updates := map[string]interface{}{}
	if req.Title != "" {
		updates["title"] = req.Title
	}
	if req.Description != "" {
		updates["description"] = req.Description
	}
	if req.StartDate != "" {
		if t, _ := parseTime(req.StartDate); !t.IsZero() {
			updates["start_date"] = t
		}
	}
	if req.EndDate != "" {
		if t, _ := parseTime(req.EndDate); !t.IsZero() {
			updates["end_date"] = t
		}
	}
	if req.Location != "" {
		updates["location"] = req.Location
	}
	if req.Link != "" {
		updates["link"] = req.Link
	}
	if req.Color != "" {
		updates["color"] = req.Color
	}
	if req.Reminder != nil {
		updates["reminder"] = *req.Reminder
	}
	if req.Type != "" {
		updates["type"] = req.Type
	}

	if err := s.repo.UpdateCalendarEvent(event, updates); err != nil {
		return nil, err
	}

	return event, nil
}

func (s *Service) DeleteCalendarEvent(eventID, userID uint) error {
	return s.repo.DeleteCalendarEvent(eventID, userID)
}

func (s *Service) GetInvites(userID uint, page, limit int) ([]SphereInvite, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}

	return s.repo.GetInvites(userID, page, limit)
}

func (s *Service) GetInviteByID(inviteID, userID uint) (*SphereInvite, error) {
	return s.repo.GetInviteByID(inviteID, userID)
}

func (s *Service) AcceptInvite(inviteID, userID uint) (*SphereInvite, error) {
	invite, err := s.repo.GetInviteByID(inviteID, userID)
	if err != nil {
		return nil, err
	}

	if invite.Status != "pending" {
		return nil, errors.New("invite already processed")
	}

	if err := s.repo.UpdateInviteStatus(invite, "accepted"); err != nil {
		return nil, err
	}

	s.notifyInviter(invite, userID, "accepted")

	return invite, nil
}

func (s *Service) DeclineInvite(inviteID, userID uint) (*SphereInvite, error) {
	invite, err := s.repo.GetInviteByID(inviteID, userID)
	if err != nil {
		return nil, err
	}

	if invite.Status != "pending" {
		return nil, errors.New("invite already processed")
	}

	if err := s.repo.UpdateInviteStatus(invite, "declined"); err != nil {
		return nil, err
	}

	s.notifyInviter(invite, userID, "declined")

	return invite, nil
}

// notifyInviter tells the inviting institution that the invitee responded.
// Only a claimed + approved institution has an inbox identity (D-Q13: silent
// otherwise). sphere_invites.institution_id semantics are data-dependent (no
// backend creation site): it may be an institution_users.id directly, or a
// college id claimed via institution_users.college_id. Exact row match wins;
// the college claim path is the fallback. Silent when neither resolves.
func (s *Service) notifyInviter(invite *SphereInvite, userID uint, response string) {
	if s.notifier == nil || invite.InstitutionID == 0 {
		return
	}
	instUserID, err := s.repo.ApprovedInstitutionUserByID(invite.InstitutionID)
	if err != nil || instUserID == 0 {
		instUserID, err = s.repo.ApprovedInstitutionUserID(invite.InstitutionID)
		if err != nil || instUserID == 0 {
			return
		}
	}
	data := map[string]any{"name": "Someone", "response": response}
	if name, err := s.repo.UserNameByID(userID); err == nil && name != "" {
		data["name"] = name
	}
	_ = s.notifier.Notify(context.Background(), notification.NotifyRequest{
		EventKey:   notification.EventSocialInviteAccepted,
		Recipients: []notification.Ref{{Type: "institution", ID: instUserID}},
		Data:       data,
	})
}

func (s *Service) SaveInvite(inviteID, userID uint) (*SphereInvite, error) {
	invite, err := s.repo.GetInviteByID(inviteID, userID)
	if err != nil {
		return nil, err
	}

	if err := s.repo.UpdateInviteStatus(invite, "saved"); err != nil {
		return nil, err
	}

	return invite, nil
}

func (s *Service) GetBookmarks(userID uint, page, limit int) ([]Bookmark, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 20
	}

	return s.repo.GetBookmarks(userID, page, limit)
}

func (s *Service) CreateBookmark(userID uint, req BookmarkRequest) (*Bookmark, error) {
	if s.repo.BookmarkExists(userID, req.ItemID, req.ItemType) {
		return nil, errors.New("already bookmarked")
	}

	bookmark := &Bookmark{
		UserID:   userID,
		ItemID:   req.ItemID,
		ItemType: req.ItemType,
	}

	if err := s.repo.CreateBookmark(bookmark); err != nil {
		return nil, err
	}

	if req.ItemType == "college" {
		s.notifyBookmarkSaved(userID, req.ItemID, "college")
	} else if req.ItemType == "scholarship" {
		s.notifyBookmarkSaved(userID, req.ItemID, "scholarship")
	}

	return bookmark, nil
}

// notifyBookmarkSaved emits content.saved to the acting user's inbox.
// The item name resolves via raw-SQL lookup; falls back to the type label
// when the row is missing so the template contract always holds.
func (s *Service) notifyBookmarkSaved(userID, itemID uint, itemType string) {
	if s.notifier == nil {
		return
	}
	item := itemType
	if itemType == "college" {
		if name, err := s.repo.CollegeNameByID(itemID); err == nil && name != "" {
			item = name
		}
	} else if name, err := s.repo.ScholarshipNameByID(itemID); err == nil && name != "" {
		item = name
	}
	_ = s.notifier.Notify(context.Background(), notification.NotifyRequest{
		EventKey:   notification.EventContentSaved,
		Recipients: []notification.Ref{{Type: "user", ID: userID}},
		Data:       map[string]any{"item": item},
	})
}

func (s *Service) DeleteBookmark(bookmarkID, userID uint) error {
	return s.repo.DeleteBookmark(bookmarkID, userID)
}

func (s *Service) GetBookmarksByType(userID uint, itemType string) ([]Bookmark, error) {
	return s.repo.GetBookmarksByType(userID, itemType)
}

func (s *Service) GetDashboardStats(userID uint) (*DashboardStats, error) {
	applicationsSubmitted, err := s.repo.CountAdmissions(userID)
	if err != nil {
		return nil, err
	}

	savedColleges, err := s.repo.CountBookmarksByType(userID, "college")
	if err != nil {
		return nil, err
	}

	savedScholarships, err := s.repo.CountBookmarksByType(userID, "scholarship")
	if err != nil {
		return nil, err
	}

	scholarshipsApplied, err := s.repo.CountScholarshipApplications(userID)
	if err != nil {
		return nil, err
	}

	activeInvites, err := s.repo.CountActiveInvites(userID)
	if err != nil {
		return nil, err
	}

	unreadMessages, err := s.repo.CountUnreadMessages(userID)
	if err != nil {
		return nil, err
	}

	upcomingDeadlines, err := s.repo.CountUpcomingEvents(userID)
	if err != nil {
		return nil, err
	}

	savedResources, err := s.repo.CountBookmarksByType(userID, "study-resource")
	if err != nil {
		return nil, err
	}

	profileCompletion := 0
	steps := []ProfileStep{}
	user, err := s.repo.GetUserByID(userID)
	if err == nil && user != nil {
		educationCount, _ := s.repo.CountEducationEntries(userID)
		profileCompletion = computeProfileCompletion(user, educationCount)
		steps = profileSteps(user, educationCount)
	}

	return &DashboardStats{
		ApplicationsSubmitted: int(applicationsSubmitted),
		SavedColleges:         int(savedColleges),
		SavedScholarships:     int(savedScholarships),
		ScholarshipsApplied:   int(scholarshipsApplied),
		ActiveInvites:         int(activeInvites),
		UnreadMessages:        int(unreadMessages),
		UpcomingDeadlines:     int(upcomingDeadlines),
		ProfileCompletion:     profileCompletion,
		SavedResources:        int(savedResources),
		ProfileSteps:          steps,
	}, nil
}

func computeProfileCompletion(user *auth.User, educationCount int64) int {
	steps := profileSteps(user, educationCount)
	score := 0
	for _, step := range steps {
		if step.Done {
			score++
		}
	}
	percent := (score * 100) / len(steps)
	if percent > 100 {
		percent = 100
	}
	return percent
}

// profileSteps is the single list of profile checks; the percentage and the
// dashboard's "what is missing" list both read it, so they cannot drift.
func profileSteps(user *auth.User, educationCount int64) []ProfileStep {
	return []ProfileStep{
		{"first_name", "Add your first name", user.FirstName != ""},
		{"last_name", "Add your last name", user.LastName != ""},
		{"phone", "Add a phone number", user.Phone != ""},
		{"date_of_birth", "Add your date of birth", user.DateOfBirth != ""},
		{"gender", "Choose your gender", user.Gender != ""},
		{"nationality", "Add your nationality", user.Nationality != ""},
		{"address", "Add your address", user.Address != ""},
		{"bio", "Write a short bio", user.Bio != ""},
		{"onboarding", "Finish onboarding", user.Preferences != nil && user.Preferences.OnboardingCompleted},
		{"photo", "Upload a profile photo", user.ImageURL != ""},
		{"education", "Add your education", educationCount > 0},
		{"email", "Add your email", user.Email != ""},
	}
}

// ProfileCompletion is the exported form of computeProfileCompletion, for
// callers outside this package that need the same answer this dashboard shows.
//
// It exists because the coin economy's INSUFFICIENT_COINS body
// (docs/coin-system/03-api-contract.md §2.3) has to decide whether to offer
// "complete your profile" as a way to earn. That decision must be the same one
// the profile page and this dashboard make, and a second implementation of
// twelve checks inside internal/coins would be free to drift: the student would
// be told their profile is incomplete on a screen that shows it complete.
//
// Exported rather than reimplemented, and returns the PERCENT so a caller that
// wants a threshold can pick its own. 100 means all twelve checks passed.
func ProfileCompletion(user *auth.User, educationCount int64) int {
	if user == nil {
		return 0
	}
	return computeProfileCompletion(user, educationCount)
}

// ProfileComplete is the boolean form, for a caller that only needs "is this
// done" — which is the question the coin economy's ways_to_earn list asks.
//
// The threshold is 100 rather than "some high score" on purpose: the profile
// award is paid as a five-instalment ladder over twelve checks, and a partial
// profile is not a finished one. A student told to "finish" a profile that is
// 11/12 complete is being told to chase a coin award that will not arrive.
func (s *Service) ProfileComplete(ctx context.Context, userID uint) (bool, error) {
	percent, err := s.ProfileCompletionPercent(ctx, userID)
	if err != nil {
		return false, err
	}
	return percent >= 100, nil
}

// PhoneOnFile reports whether the account has a phone number worth contacting a
// student on.
//
// ── NOT verification, and labelled so ─────────────────────────────────────
//
// This answers "does this student have a usable phone number on file", and it
// deliberately does not pretend to answer "does this number belong to them". Real
// verification needs an OTP flow that does not exist in this codebase, and inventing
// one here would make every caller believe the invite's phone condition had been
// checked when it has not.
//
// It exists because 04 §5.2's second qualification condition cannot be left
// unanswerable forever, and with it unset the entire referral programme pays nothing.
// The risk that actually needs the OTP check is carried instead by the controls that
// are independent of it: 100% profile completion, a seven-day hold, and a ten-per
// month cap — and the referral-share-of-issuance figure on the economy health
// dashboard watches the aggregate for abuse.
//
// The check is deliberately forgiving — it admits spaces, dashes and a leading '+',
// because students type every format — but not so forgiving that a single initial or
// an email-address passes. It does NOT decide country, and it never claims to have
// sent an SMS.
func (s *Service) PhoneOnFile(ctx context.Context, userID uint) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		return false, err
	}
	if user == nil {
		return false, nil
	}
	return looksLikePhoneNumber(user.Phone), nil
}

// looksLikePhoneNumber is the minimum a "phone on file" check can honestly claim.
func looksLikePhoneNumber(raw string) bool {
	digits := 0
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == ' ' || r == '-' || r == '+' || r == '(' || r == ')':
			// allowed separators, '+' admits the country code
		default:
			return false
		}
	}
	// Seven is a landline floor and deliberately not a mobile-country check.
	return digits >= 7
}

// ProfileCompletionPercent is ProfileComplete's percentage form, and it exists
// because the profile AWARD is a five-instalment ladder over the same twelve
// checks, so it needs to know how far along the student is, not just whether
// they are finished.
//
// Both forms read through this one method rather than each loading the user and
// the education count separately: a second implementation of the lookup is a
// second answer to "how complete is this profile", and the two disagreeing would
// mean the wallet offering to pay for a step the dashboard says is already done.
func (s *Service) ProfileCompletionPercent(ctx context.Context, userID uint) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		return 0, err
	}
	if user == nil {
		return 0, nil
	}
	educationCount, err := s.repo.CountEducationEntries(userID)
	if err != nil {
		return 0, err
	}
	return ProfileCompletion(user, educationCount), nil
}

func (s *Service) GetRecentApplications(userID uint) ([]RecentApplication, error) {
	admissions, err := s.repo.GetRecentAdmissions(userID, 5)
	if err != nil {
		return nil, err
	}

	apps := make([]RecentApplication, len(admissions))
	for i, a := range admissions {
		institution := ""
		if a.College.Name != "" {
			institution = a.College.Name
		}
		apps[i] = RecentApplication{
			ID:          a.ID,
			Institution: institution,
			Program:     a.ProgramName,
			Type:        a.ProgramLevel,
			Status:      a.Status,
			UpdatedAt:   a.UpdatedAt.Format(time.RFC3339),
		}
	}
	return apps, nil
}

func (s *Service) GetMyApplications(userID uint, page, limit int) ([]MyApplication, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 20
	}

	admissions, total, err := s.repo.GetUserAdmissions(userID, page, limit)
	if err != nil {
		return nil, 0, err
	}

	apps := make([]MyApplication, len(admissions))
	for i, a := range admissions {
		institution := ""
		if a.College.Name != "" {
			institution = a.College.Name
		}
		apps[i] = MyApplication{
			ID:          a.ID,
			Institution: institution,
			Program:     a.ProgramName,
			Type:        a.ProgramLevel,
			Status:      a.Status,
			AppliedDate: a.CreatedAt.Format(time.RFC3339),
		}
	}
	return apps, total, nil
}
