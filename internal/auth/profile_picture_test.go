package auth

import (
	"fmt"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestReplaceProfilePictureDeletesTheOldFile(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&User{}, &InstitutionUser{}, &ScholarshipProviderUser{}, &EducationEntry{}); err != nil {
		t.Fatal(err)
	}
	mk := func(email, img string) uint {
		u := User{FirstName: "A", LastName: "B", Email: email, Role: "student", ImageURL: img}
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	store := &fakeDocStore{objects: map[string][]byte{}}
	svc := NewService(NewRepository(db))
	svc.docs = store

	cases := []struct {
		name     string
		old      string
		sharedBy string // another user holding the same picture
		removed  []string
	}{
		{"own old upload is removed", "/uploads/profiles/old.jpg", "", []string{"profiles/old.jpg"}},
		{"a google picture is not a file of ours", "https://lh3.googleusercontent.com/a", "", nil},
		{"a file outside profiles is left alone", "/uploads/forum/x.jpg", "", nil},
		{"a path trick is left alone", "/uploads/profiles/../forum/x.jpg", "", nil},
		{"a file another user also points at is kept", "/uploads/profiles/shared.jpg", "/uploads/profiles/shared.jpg", nil},
		{"no old picture removes nothing", "", "", nil},
		{"same url again removes nothing", "/uploads/profiles/new.jpg", "", nil},
	}
	for i, c := range cases {
		store.removed = nil
		id := mk(fmt.Sprintf("u%d@x.com", i), c.old)
		if c.sharedBy != "" {
			mk(fmt.Sprintf("other%d@x.com", i), c.sharedBy)
		}
		if _, err := svc.ReplaceProfilePicture(id, "/uploads/profiles/new.jpg"); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if fmt.Sprint(store.removed) != fmt.Sprint(c.removed) {
			t.Errorf("%s: removed %v, want %v", c.name, store.removed, c.removed)
		}
		var u User
		db.First(&u, id)
		if u.ImageURL != "/uploads/profiles/new.jpg" {
			t.Errorf("%s: image_url = %q", c.name, u.ImageURL)
		}
	}
}
