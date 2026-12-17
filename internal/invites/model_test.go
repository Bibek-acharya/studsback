package invites

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestEnsureSchema(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := EnsureSchema(db); err != nil {
			t.Fatalf("EnsureSchema run %d: %v", i+1, err)
		}
	}
	for _, table := range []string{"referral_invites", "referral_invite_sends", "invite_suppressions"} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("missing table %s", table)
		}
	}

	row := func(referrer uint, status string) error {
		return db.Create(&Invite{ReferrerUserID: referrer, EmailNormalized: "a@x.com", MailboxKey: "a@x.com", Status: status}).Error
	}
	if err := row(1, StatusCancelled); err != nil {
		t.Fatal(err)
	}
	if err := row(1, StatusCancelled); err != nil {
		t.Fatalf("cancelled rows must not collide: %v", err)
	}
	if err := row(1, StatusPending); err != nil {
		t.Fatalf("re-invite after cancel: %v", err)
	}
	if err := row(1, StatusJoined); err == nil {
		t.Fatal("second non-cancelled row for same referrer and address was accepted")
	}
	if err := row(2, StatusPending); err != nil {
		t.Fatalf("another referrer, same address: %v", err)
	}

	if err := db.Create(&Suppression{EmailHash: "h"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&Suppression{EmailHash: "h"}).Error; err == nil {
		t.Fatal("duplicate suppression hash accepted")
	}
}
