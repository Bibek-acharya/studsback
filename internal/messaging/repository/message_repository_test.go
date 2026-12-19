package repository

import (
	"testing"
	"time"

	"studsphere/backend/internal/messaging/domain"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func seedMessages(t *testing.T, n int) MessageRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.Message{}); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for i := 1; i <= n; i++ {
		m := domain.Message{ConversationID: 1, SenderType: "student", SenderID: 7, ClientMessageID: "c", Content: "m", CreatedAt: base.Add(time.Duration(i) * time.Minute)}
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	// A message in another conversation must never show up.
	db.Create(&domain.Message{ConversationID: 2, SenderType: "student", SenderID: 7, ClientMessageID: "x", Content: "other", CreatedAt: base.Add(999 * time.Minute)})
	return NewMessageRepository(db)
}

func ids(ms []domain.Message) []uint {
	out := make([]uint, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

// A long conversation must open on its latest messages. The first page is the
// newest `limit`, still ordered oldest to newest so the chat reads top to bottom.
func TestGetByConversationIDReturnsNewestPageOldestFirst(t *testing.T) {
	repo := seedMessages(t, 10)
	got, err := repo.GetByConversationID(1, 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := []uint{7, 8, 9, 10}; !equal(ids(got), want) {
		t.Fatalf("first page = %v, want %v (the latest four, oldest first)", ids(got), want)
	}
}

func TestGetByConversationIDOffsetPagesBackInTime(t *testing.T) {
	repo := seedMessages(t, 10)
	got, _ := repo.GetByConversationID(1, 4, 4)
	if want := []uint{3, 4, 5, 6}; !equal(ids(got), want) {
		t.Fatalf("second page = %v, want %v", ids(got), want)
	}
	last, _ := repo.GetByConversationID(1, 4, 8)
	if want := []uint{1, 2}; !equal(ids(last), want) {
		t.Fatalf("last page = %v, want %v", ids(last), want)
	}
}

func TestGetByConversationIDLimitOneIsTheNewest(t *testing.T) {
	repo := seedMessages(t, 10)
	got, _ := repo.GetByConversationID(1, 1, 0)
	if want := []uint{10}; !equal(ids(got), want) {
		t.Fatalf("got %v, want the newest message %v (the chat polls with limit 1)", ids(got), want)
	}
}

func equal(a, b []uint) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
