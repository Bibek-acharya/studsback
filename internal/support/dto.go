package support

import "time"

type Attachment struct {
	Key  string
	Name string
}

type CreateInput struct {
	Topic      string
	Subject    string
	Message    string
	Attachment *Attachment
}

type TicketSummary struct {
	ID            uint      `json:"id"`
	Code          string    `json:"code"`
	Topic         string    `json:"topic"`
	Subject       string    `json:"subject"`
	Status        string    `json:"status"`
	LastPreview   string    `json:"last_preview"`
	LastMessageAt time.Time `json:"last_message_at"`
}

type MessageView struct {
	ID             uint      `json:"id"`
	AuthorType     string    `json:"author_type"`
	Body           string    `json:"body"`
	HasAttachment  bool      `json:"has_attachment"`
	AttachmentName string    `json:"attachment_name,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type TicketDetail struct {
	TicketSummary
	Messages []MessageView `json:"messages"`
}
