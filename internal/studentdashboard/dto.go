package studentdashboard

import "time"

type DashboardStats struct {
	ApplicationsSubmitted int `json:"applications_submitted"`
	SavedColleges         int `json:"saved_colleges"`
	SavedScholarships     int `json:"saved_scholarships"`
	ScholarshipsApplied   int `json:"scholarships_applied"`
	ActiveInvites         int `json:"active_invites"`
	UnreadMessages        int `json:"unread_messages"`
	UpcomingDeadlines     int `json:"upcoming_deadlines"`
	ProfileCompletion     int `json:"profile_completion"`
	// SavedResources counts bookmarked study resources.
	SavedResources int `json:"saved_resources"`
	// ProfileSteps lists every profile check so the dashboard can point at
	// what is still missing.
	ProfileSteps []ProfileStep `json:"profile_steps"`
}

// ProfileStep is one check behind the profile completion percentage.
type ProfileStep struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Done  bool   `json:"done"`
}

type RecentApplication struct {
	ID          uint   `json:"id"`
	Institution string `json:"institution"`
	Program     string `json:"program"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	UpdatedAt   string `json:"updated_at"`
}

type MyApplication struct {
	ID          uint   `json:"id"`
	Institution string `json:"institution"`
	Program     string `json:"program"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	AppliedDate string `json:"applied_date"`
	Deadline    string `json:"deadline"`
	Location    string `json:"location"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required,min=6"`
}

type CalendarEventRequest struct {
	Title           string `json:"title"`
	Description     string `json:"description"`
	StartDate       string `json:"start_date"`
	EndDate         string `json:"end_date"`
	Location        string `json:"location"`
	Link            string `json:"link"`
	Color           string `json:"color"`
	Reminder        bool   `json:"reminder"`
	ReminderMinutes *int   `json:"reminder_minutes"`
	Type            string `json:"type"`
	AllDay          bool   `json:"all_day"`
}

// CalendarEventUpdateRequest uses pointers throughout so that a field can be
// cleared as well as changed: absent means keep, "" means empty.
type CalendarEventUpdateRequest struct {
	Title           *string `json:"title"`
	Description     *string `json:"description"`
	StartDate       *string `json:"start_date"`
	EndDate         *string `json:"end_date"`
	Location        *string `json:"location"`
	Link            *string `json:"link"`
	Color           *string `json:"color"`
	Reminder        *bool   `json:"reminder"`
	ReminderMinutes *int    `json:"reminder_minutes"`
	Type            *string `json:"type"`
	AllDay          *bool   `json:"all_day"`
	Done            *bool   `json:"done"`
}

type CalendarEventResponse struct {
	ID              uint      `json:"id"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	UserID          uint      `json:"user_id"`
	Title           string    `json:"title"`
	Description     string    `json:"description"`
	StartDate       time.Time `json:"start_date"`
	EndDate         time.Time `json:"end_date"`
	Location        string    `json:"location"`
	Link            string    `json:"link"`
	Color           string    `json:"color"`
	Reminder        bool      `json:"reminder"`
	ReminderMinutes int       `json:"reminder_minutes"`
	Type            string    `json:"type"`
	AllDay          bool      `json:"all_day"`
	Done            bool      `json:"done"`
}

type BookmarkRequest struct {
	ItemID   uint   `json:"item_id" binding:"required"`
	ItemType string `json:"type" binding:"required"`
}

type BookmarkResponse struct {
	ID        uint      `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UserID    uint      `json:"user_id"`
	ItemID    uint      `json:"item_id"`
	ItemType  string    `json:"type"`
}
