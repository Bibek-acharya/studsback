package support

import (
	"time"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) DB() *gorm.DB { return r.db }

func (r *Repository) CountCreatedSince(userID uint, since time.Time) (int64, error) {
	var n int64
	err := r.db.Model(&Ticket{}).Where("user_id = ? AND created_at > ?", userID, since).Count(&n).Error
	return n, err
}

// FindForUser loads a ticket owned by userID.
func (r *Repository) FindForUser(userID, ticketID uint) (*Ticket, error) {
	var t Ticket
	if err := r.db.Where("id = ? AND user_id = ?", ticketID, userID).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repository) FindByID(ticketID uint) (*Ticket, error) {
	var t Ticket
	if err := r.db.First(&t, ticketID).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// List returns tickets newest-activity first. userID 0 means all users.
// status is "open" (open + awaiting_student), "resolved", or "" for all.
func (r *Repository) List(userID uint, status string) ([]Ticket, error) {
	q := r.db.Model(&Ticket{})
	if userID != 0 {
		q = q.Where("user_id = ?", userID)
	}
	switch status {
	case "open":
		q = q.Where("status IN ?", []string{StatusOpen, StatusAwaitingStudent})
	case StatusResolved:
		q = q.Where("status = ?", StatusResolved)
	}
	var out []Ticket
	err := q.Order("last_message_at DESC, id DESC").Find(&out).Error
	return out, err
}

func (r *Repository) Messages(ticketID uint) ([]Message, error) {
	var out []Message
	err := r.db.Where("ticket_id = ?", ticketID).Order("created_at ASC, id ASC").Find(&out).Error
	return out, err
}
