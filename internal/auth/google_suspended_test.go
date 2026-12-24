package auth

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestGoogleLoginRejectsSuspendedStudent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&User{}, &InstitutionUser{}, &ScholarshipProviderUser{}); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	if err := repo.CreateUser(&User{Email: "s@example.com", FirstName: "S", LastName: "T", Role: "student", Status: "suspended"}); err != nil {
		t.Fatal(err)
	}

	got, err := NewService(repo).GoogleLoginOrRegister("g-1", "s@example.com", "S", "T", "", "")
	if err == nil || got != nil {
		t.Fatalf("suspended student signed in: %v %v", got, err)
	}
}
