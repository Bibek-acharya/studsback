package studentdashboard

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"studsphere/backend/internal/shared/catalog"
	"studsphere/backend/internal/shared/response"
)

// StudyClass is the class a student studies in ("Grade 12 · Science"). The
// Study Resources pages use it to pick recommendations. One row per student.
type StudyClass struct {
	UserID    uint   `gorm:"primaryKey" json:"-"`
	Level     string `gorm:"type:varchar(40);not null;default:''" json:"level"`
	Faculty   string `gorm:"type:varchar(60);not null;default:''" json:"faculty"`
	UpdatedAt int64  `gorm:"autoUpdateTime" json:"-"`
}

func (StudyClass) TableName() string { return "study_class_preferences" }

type StudyClassRequest struct {
	Level   string `json:"level"`
	Faculty string `json:"faculty"`
}

type StudyClassResponse struct {
	Level   string `json:"level"`
	Faculty string `json:"faculty"`
}

var errBadStudyClass = errors.New("level or faculty is not a supported value")

func (s *Service) GetStudyClass(userID uint) (StudyClassResponse, error) {
	var row StudyClass
	err := s.repo.db.Where("user_id = ?", userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return StudyClassResponse{}, nil
	}
	if err != nil {
		return StudyClassResponse{}, err
	}
	return StudyClassResponse{Level: row.Level, Faculty: row.Faculty}, nil
}

func (s *Service) SetStudyClass(userID uint, req StudyClassRequest) (StudyClassResponse, error) {
	level, okL := catalog.OneOf(req.Level, catalog.Levels)
	faculty, okF := catalog.OneOf(req.Faculty, catalog.Faculties)
	if !okL || !okF {
		return StudyClassResponse{}, errBadStudyClass
	}
	row := StudyClass{UserID: userID, Level: level, Faculty: faculty}
	err := s.repo.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"level", "faculty", "updated_at"}),
	}).Create(&row).Error
	if err != nil {
		return StudyClassResponse{}, err
	}
	return StudyClassResponse{Level: level, Faculty: faculty}, nil
}

func (h *Handler) GetStudyClass(c *gin.Context) {
	userID, _ := c.Get("user_id")
	out, err := h.service.GetStudyClass(userID.(uint))
	if err != nil {
		log.Printf("study class: read: %v", err)
		response.Error(c, http.StatusInternalServerError, "Failed to load your class")
		return
	}
	response.Success(c, http.StatusOK, "Study class", out)
}

func (h *Handler) SetStudyClass(c *gin.Context) {
	userID, _ := c.Get("user_id")
	var req StudyClassRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request body")
		return
	}
	out, err := h.service.SetStudyClass(userID.(uint), req)
	switch {
	case errors.Is(err, errBadStudyClass):
		response.Error(c, http.StatusBadRequest, err.Error())
	case err != nil:
		log.Printf("study class: save: %v", err)
		response.Error(c, http.StatusInternalServerError, "Failed to save your class")
	default:
		response.Success(c, http.StatusOK, "Study class saved", out)
	}
}
