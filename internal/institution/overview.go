package institution

import (
	"sort"
	"time"
)

// StageCount is how many applications sit at one admission status.
type StageCount struct {
	Stage string `json:"stage"`
	Count int64  `json:"count"`
}

// ProgramApplications is one row of "Most applied programs".
type ProgramApplications struct {
	Program string `json:"program"`
	Count   int64  `json:"count"`
}

// UpcomingItem is something on the institution's calendar: an entrance exam,
// a counselling session or an event.
type UpcomingItem struct {
	Kind  string    `json:"kind"`
	Title string    `json:"title"`
	At    time.Time `json:"at"`
}

// OverviewResponse is everything the college dashboard landing shows beyond the
// headline counts.
type OverviewResponse struct {
	Pipeline    []StageCount          `json:"pipeline"`
	TopPrograms []ProgramApplications `json:"top_programs"`
	Upcoming    []UpcomingItem        `json:"upcoming"`
}

// AdmissionPipeline counts a college's applications per status, biggest first.
func (r *Repository) AdmissionPipeline(collegeID uint) ([]StageCount, error) {
	var rows []StageCount
	err := r.db.Table("admissions").
		Select("status AS stage, COUNT(*) AS count").
		Where("college_id = ? AND deleted_at IS NULL", collegeID).
		Group("status").Order("count DESC, stage ASC").Scan(&rows).Error
	return rows, err
}

// TopAppliedPrograms returns the programs with the most applications.
func (r *Repository) TopAppliedPrograms(collegeID uint, limit int) ([]ProgramApplications, error) {
	var rows []ProgramApplications
	err := r.db.Table("admissions").
		Select("program_name AS program, COUNT(*) AS count").
		Where("college_id = ? AND deleted_at IS NULL", collegeID).
		Group("program_name").Order("count DESC, program ASC").Limit(limit).Scan(&rows).Error
	return rows, err
}

// CountAdmissionsByStatus counts a college's applications with any of the
// given statuses.
func (r *Repository) CountAdmissionsByStatus(collegeID uint, statuses ...string) (int64, error) {
	var count int64
	err := r.db.Table("admissions").
		Where("college_id = ? AND status IN ? AND deleted_at IS NULL", collegeID, statuses).
		Count(&count).Error
	return count, err
}

// CountActivePrograms counts programs that are not switched off.
func (r *Repository) CountActivePrograms(instID uint) (int64, error) {
	var count int64
	err := r.db.Model(&InstitutionProgram{}).
		Where("institution_id = ? AND status = ?", instID, "active").Count(&count).Error
	return count, err
}

// UpcomingForInstitution merges the next entrance exams, counselling sessions
// and published events into one list ordered by time.
func (r *Repository) UpcomingForInstitution(instID uint, from time.Time, limit int) ([]UpcomingItem, error) {
	var items []UpcomingItem

	var entrances []InstitutionEntrance
	if err := r.db.Where("institution_id = ? AND date >= ?", instID, from).
		Order("date ASC").Limit(limit).Find(&entrances).Error; err != nil {
		return nil, err
	}
	for _, e := range entrances {
		items = append(items, UpcomingItem{Kind: "Entrance", Title: e.Title, At: e.Date})
	}

	var sessions []InstitutionCounsellingSession
	if err := r.db.Where("institution_id = ? AND scheduled_at >= ? AND status = ?", instID, from, "scheduled").
		Order("scheduled_at ASC").Limit(limit).Find(&sessions).Error; err != nil {
		return nil, err
	}
	for _, s := range sessions {
		items = append(items, UpcomingItem{Kind: "Counselling", Title: s.Title, At: s.ScheduledAt})
	}

	var events []InstitutionEvent
	if err := r.db.Where("institution_id = ? AND start_date >= ? AND status = ?", instID, from, "published").
		Order("start_date ASC").Limit(limit).Find(&events).Error; err != nil {
		return nil, err
	}
	for _, e := range events {
		if e.StartDate != nil {
			items = append(items, UpcomingItem{Kind: "Event", Title: e.Name, At: *e.StartDate})
		}
	}

	sort.Slice(items, func(i, j int) bool { return items[i].At.Before(items[j].At) })
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// GetOverview builds the landing's lists. The application figures need the
// institution's college; an institution without one simply has none.
func (s *Service) GetOverview(instID uint) (*OverviewResponse, error) {
	out := &OverviewResponse{
		Pipeline:    []StageCount{},
		TopPrograms: []ProgramApplications{},
		Upcoming:    []UpcomingItem{},
	}
	if college, err := s.repo.FindCollegeByUniversityID(instID); err == nil {
		pipeline, err := s.repo.AdmissionPipeline(college.ID)
		if err != nil {
			return nil, err
		}
		top, err := s.repo.TopAppliedPrograms(college.ID, 5)
		if err != nil {
			return nil, err
		}
		out.Pipeline = append(out.Pipeline, pipeline...)
		out.TopPrograms = append(out.TopPrograms, top...)
	}
	upcoming, err := s.repo.UpcomingForInstitution(instID, time.Now(), 6)
	if err != nil {
		return nil, err
	}
	out.Upcoming = append(out.Upcoming, upcoming...)
	return out, nil
}
