package forum

import (
	"reflect"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestForumMediaKeys(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"/uploads/forum/a.jpg", []string{"forum/a.jpg"}},
		{"/uploads/support/a.pdf", nil},
		{"/uploads/private/x.mp4", nil},
		{"/uploads/study-resources/x.pdf", nil},
		{"/uploads/forum/../private/x", nil},
		{"/uploads/forum/%2e%2e/x", nil},
		{"/uploads/forum/", nil},
		{"/uploads/forumx/a.jpg", nil},
		{"https://evil.example/uploads/forum/a.jpg", nil},
		{`["/uploads/forum/a.jpg","/uploads/support/b.pdf","/uploads/forum/c.png"]`, []string{"forum/a.jpg", "forum/c.png"}},
	}
	for _, c := range cases {
		if got := forumMediaKeys(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("forumMediaKeys(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func newMediaService(t *testing.T) (*Service, *gorm.DB, *[]string) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&ForumPost{}, &ForumComment{}, &ForumDraft{}); err != nil {
		t.Fatal(err)
	}
	var deleted []string
	s := NewService(NewRepository(db), nil)
	s.deleteObject = func(key string) error { deleted = append(deleted, key); return nil }
	return s, db, &deleted
}

func TestDeletePostFiles(t *testing.T) {
	t.Run("sole reference is deleted", func(t *testing.T) {
		s, _, deleted := newMediaService(t)
		s.deletePostFiles(ForumPost{ImageURL: "/uploads/forum/a.jpg", VideoURL: "/uploads/forum/v.mp4"})
		if !reflect.DeepEqual(*deleted, []string{"forum/a.jpg", "forum/v.mp4"}) {
			t.Fatalf("deleted %v", *deleted)
		}
	})
	t.Run("file used by another post is kept", func(t *testing.T) {
		s, db, deleted := newMediaService(t)
		db.Create(&ForumPost{UserID: 2, Category: "General", Title: "t", Content: "c", ImageURL: "/uploads/forum/a.jpg"})
		s.deletePostFiles(ForumPost{ImageURL: "/uploads/forum/a.jpg"})
		if len(*deleted) != 0 {
			t.Fatalf("deleted %v", *deleted)
		}
	})
	t.Run("file used by a comment is kept", func(t *testing.T) {
		s, db, deleted := newMediaService(t)
		db.Create(&ForumComment{UserID: 2, PostID: 9, Content: "c", ImageURL: "/uploads/forum/a.jpg"})
		s.deletePostFiles(ForumPost{ImageURL: "/uploads/forum/a.jpg"})
		if len(*deleted) != 0 {
			t.Fatalf("deleted %v", *deleted)
		}
	})
	t.Run("foreign prefix is untouched", func(t *testing.T) {
		s, _, deleted := newMediaService(t)
		s.deletePostFiles(ForumPost{ImageURL: "/uploads/support/a.pdf", VideoURL: "/uploads/private/x.mp4"})
		if len(*deleted) != 0 {
			t.Fatalf("deleted %v", *deleted)
		}
	})
	t.Run("lookup failure keeps the file", func(t *testing.T) {
		s, db, deleted := newMediaService(t)
		if err := db.Migrator().DropTable(&ForumPost{}); err != nil {
			t.Fatal(err)
		}
		s.deletePostFiles(ForumPost{ImageURL: "/uploads/forum/a.jpg"})
		if len(*deleted) != 0 {
			t.Fatalf("deleted %v", *deleted)
		}
	})
}
