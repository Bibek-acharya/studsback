package auth

import (
	"bytes"
	"log"
	"os"
	"regexp"
	"strings"
	"testing"

	"studsphere/backend/internal/shared/config"
)

func TestSendOTPDoesNotLogTheCodeWhenEmailFails(t *testing.T) {
	prev := config.AppConfig
	// Port 1 refuses the connection, so the send fails.
	config.AppConfig = &config.Config{SMTPHost: "127.0.0.1", SMTPPort: "1", SMTPUser: "sender@example.com", SMTPPass: "x"}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() {
		config.AppConfig = prev
		log.SetOutput(os.Stderr)
	})

	if err := (&Service{}).SendOTP("student@example.com", "verification"); err != nil {
		t.Fatalf("SendOTP: %v", err)
	}
	out := logs.String()
	if !strings.Contains(out, "failed to send OTP email") {
		t.Fatalf("the send did not fail, so this proves nothing:\n%s", out)
	}
	if m := regexp.MustCompile(`\b\d{6}\b`).FindString(out); m != "" || strings.Contains(out, "DEV OTP") {
		t.Fatalf("the one-time code was written to the log:\n%s", out)
	}
}
