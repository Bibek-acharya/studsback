package feedback

import (
	"context"

	"studsphere/backend/internal/notification"
)

type Service struct {
	repo     *Repository
	notifier notification.Notifier
}

func NewService(repo *Repository, notifier notification.Notifier) *Service {
	return &Service{repo: repo, notifier: notifier}
}

func (s *Service) SubmitFeedback(userID uint, req CreateFeedbackRequest) (*Feedback, error) {
	feedback := &Feedback{
		UserID:      userID,
		Rating:      req.Rating,
		Experience:  req.Experience,
		Designation: req.Designation,
		Email:       req.Email,
	}
	if err := s.repo.Create(feedback); err != nil {
		return nil, err
	}
	s.notifyFeedbackReceived(s.submitterName(userID, req.Email))
	return feedback, nil
}

func (s *Service) SubmitTestimonial(req CreateTestimonialRequest) (*Feedback, error) {
	f := &Feedback{
		Rating:      req.Rating,
		Experience:  req.Review,
		Designation: req.Designation,
	}
	if err := s.repo.Create(f); err != nil {
		return nil, err
	}
	if req.Name == "" {
		req.Name = "Anonymous"
	}
	s.notifyFeedbackReceived(req.Name)
	return f, nil
}

func (s *Service) SubmitAuthTestimonial(userID uint, req CreateTestimonialRequest) (*FeedbackResponse, error) {
	f := &Feedback{
		UserID:      userID,
		Rating:      req.Rating,
		Experience:  req.Review,
		Designation: req.Designation,
		Email:       req.Email,
	}
	if err := s.repo.Create(f); err != nil {
		return nil, err
	}
	s.notifyFeedbackReceived(s.submitterName(userID, ""))

	responses, err := s.buildResponse([]Feedback{*f})
	if err != nil {
		return nil, err
	}
	if len(responses) == 0 {
		return nil, nil
	}
	return &responses[0], nil
}

func (s *Service) buildResponse(feedbacks []Feedback) ([]FeedbackResponse, error) {
	userIDs := make([]uint, 0, len(feedbacks))
	for _, f := range feedbacks {
		if f.UserID > 0 {
			userIDs = append(userIDs, f.UserID)
		}
	}

	profiles, err := s.repo.GetUserProfiles(userIDs)
	if err != nil {
		return nil, err
	}

	responses := make([]FeedbackResponse, 0, len(feedbacks))
	for _, f := range feedbacks {
		resp := FeedbackResponse{
			ID:         f.ID,
			UserID:     f.UserID,
			Rating:     f.Rating,
			Experience: f.Experience,
			Email:      f.Email,
			CreatedAt:  f.CreatedAt.Format("2006-01-02T15:04:05Z"),
		}

		if f.UserID > 0 {
			if profile, ok := profiles[f.UserID]; ok {
				resp.UserName = profile.FirstName
				resp.ImageURL = profile.ImageURL
			}
			resp.Role = f.Designation
		} else {
			// Public testimonial (user_id = 0) — stored via public endpoint
			resp.Role = f.Designation
		}

		// "StudSphere User" was the old default and is still stored on existing rows.
		if resp.Role == "" || resp.Role == "StudSphere User" {
			resp.Role = "Student"
		}
		if resp.UserName == "" {
			resp.UserName = "Anonymous"
		}

		responses = append(responses, resp)
	}
	return responses, nil
}

func (s *Service) ListFeedback() ([]FeedbackResponse, error) {
	feedbacks, err := s.repo.FindAll()
	if err != nil {
		return nil, err
	}
	return s.buildResponse(feedbacks)
}

func (s *Service) DeleteFeedback(id uint) error {
	return s.repo.Delete(id)
}

func (s *Service) GetUserTestimonials(userID uint) ([]FeedbackResponse, error) {
	feedbacks, err := s.repo.FindByUserID(userID)
	if err != nil {
		return nil, err
	}
	return s.buildResponse(feedbacks)
}

func (s *Service) ListPublicFeedback(limit int) ([]FeedbackResponse, error) {
	feedbacks, err := s.repo.FindPublic(limit)
	if err != nil {
		return nil, err
	}
	// Emails are for follow-up by admins, never for the public list.
	for i := range feedbacks {
		feedbacks[i].Email = ""
	}
	return s.buildResponse(feedbacks)
}

func (s *Service) HasUserSubmitted(userID uint) (bool, error) {
	return s.repo.HasUserSubmitted(userID)
}

func (s *Service) submitterName(userID uint, fallback string) string {
	profiles, err := s.repo.GetUserProfiles([]uint{userID})
	if err == nil {
		if p, ok := profiles[userID]; ok && p.FirstName != "" {
			return p.FirstName
		}
	}
	if fallback != "" {
		return fallback
	}
	return "Anonymous"
}

func (s *Service) notifyFeedbackReceived(name string) {
	audience, _ := s.notifier.ForRoles(context.Background(), "superadmin", "admin")
	if len(audience) > 0 {
		_ = s.notifier.Notify(context.Background(), notification.NotifyRequest{
			EventKey:   notification.EventModerationFeedback,
			Recipients: audience,
			Data:       map[string]any{"name": name},
		})
	}
}
