package support

import (
	"time"

	"gorm.io/gorm"
)

const (
	StatusOpen            = "open"
	StatusAwaitingStudent = "awaiting_student"
	StatusResolved        = "resolved"
)

const (
	AuthorStudent = "student"
	AuthorStaff   = "staff"
)

var Topics = []string{"account", "resources", "mock", "uploads", "admissions", "counselling", "coins", "privacy"}

type Ticket struct {
	ID            uint      `gorm:"primarykey"`
	Code          string    `gorm:"size:20;uniqueIndex"`
	UserID        uint      `gorm:"index;not null"`
	Topic         string    `gorm:"size:32;not null"`
	Subject       string    `gorm:"size:120;not null"`
	Status        string    `gorm:"size:32;index;not null;default:open"`
	LastPreview   string    `gorm:"size:200"`
	LastMessageAt time.Time `gorm:"index"`
	ResolvedAt    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	DeletedAt     gorm.DeletedAt `gorm:"index"`
}

func (Ticket) TableName() string { return "support_tickets" }

type Message struct {
	ID             uint   `gorm:"primarykey"`
	TicketID       uint   `gorm:"index;not null"`
	AuthorType     string `gorm:"size:16;not null"`
	AuthorID       uint   `gorm:"not null"`
	Body           string `gorm:"type:text;not null"`
	AttachmentKey  string `gorm:"size:512"`
	AttachmentName string `gorm:"size:255"`
	CreatedAt      time.Time
}

func (Message) TableName() string { return "support_ticket_messages" }
