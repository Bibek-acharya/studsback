package superadminstudents

import (
	"context"
	"testing"
	"time"

	"studsphere/backend/internal/auth"
	"studsphere/backend/internal/forum"
	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/studyresources"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type notifier struct {
	notification.Notifier
	sent int
}

func (n *notifier) Notify(context.Context, notification.NotifyRequest) error { n.sent++; return nil }

func TestTickRule(t *testing.T) {
	ok := Doc{Status: "verified"}
	both := map[string]Doc{"id": ok, "see": ok}
	if !isVerified(100, both) {
		t.Fatal("complete and verified should have the tick")
	}
	if isVerified(91, both) || isVerified(100, map[string]Doc{"id": ok}) {
		t.Fatal("incomplete profile or missing document must not")
	}
	if isVerified(100, map[string]Doc{"id": ok, "see": ok, "hs": {Status: "pending"}}) {
		t.Fatal("a pending upload must not")
	}
}

func TestReportsSuspensionAndScheduledSend(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&auth.User{}, &auth.EducationEntry{}, &auth.ProfileDocument{}, &forum.ForumPost{}, &forum.ForumReport{},
		&studyresources.StudyResource{}, &Note{}, &Warning{}, &Message{}); err != nil {
		t.Fatal(err)
	}
	db.Exec(`CREATE TABLE study_resource_reports (id INTEGER PRIMARY KEY, resource_id INTEGER, user_id INTEGER, reason TEXT, details TEXT, created_at DATETIME DEFAULT CURRENT_TIMESTAMP, reviewed_at DATETIME)`)
	u := auth.User{Email: "a@example.com", FirstName: "A", LastName: "B", Role: "student", Status: "active"}
	db.Create(&u)
	post := forum.ForumPost{UserID: u.ID, Title: "p", Content: "c", Category: "g"}
	db.Create(&post)
	db.Create(&forum.ForumReport{PostID: post.ID, UserID: 99, Reasons: "Spam"})
	note := studyresources.StudyResource{Title: "n", FileName: "f", FilePath: "f", FileURL: "f", UploadedBy: u.ID}
	db.Create(&note)
	db.Exec(`INSERT INTO study_resource_reports (resource_id, user_id, reason, details) VALUES (?, 99, 'Copyright', '')`, note.ID)

	n := &notifier{}
	h := NewHandler(db, Deps{Notifier: n})
	rows, err := h.load(nil)
	if err != nil || len(rows) != 1 || len(rows[0].Reports) != 2 {
		t.Fatalf("want both reports, got %+v %v", rows, err)
	}
	if err := markReviewed(db, []uint{u.ID}); err != nil {
		t.Fatal(err)
	}
	if rows, _ = h.load(nil); len(rows[0].Reports) != 0 {
		t.Fatal("dismissed reports should not be open")
	}

	past := time.Now().Add(-time.Minute)
	db.Model(&u).Updates(map[string]any{"status": "suspended", "suspended_until": past})
	db.Create(&Message{Kind: "notification", Title: "t", Body: "b", IDs: []uint{u.ID}, SendAt: past, Status: "Scheduled"})
	h.tick(time.Now())
	h.tick(time.Now())
	var got auth.User
	db.First(&got, u.ID)
	if got.Status != "active" || n.sent != 1 {
		t.Fatalf("status %s, sent %d", got.Status, n.sent)
	}
}
