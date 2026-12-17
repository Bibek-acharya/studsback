package main

import "testing"

func TestInviteFrontendUsable(t *testing.T) {
	for _, c := range []struct {
		mode, url string
		want      bool
	}{
		{"release", "", false},
		{"release", "   ", false},
		{"release", "http://localhost:5173", false},
		{"release", "http://LOCALHOST.", false},
		{"release", "http://app.localhost:3000", false},
		{"release", "http://127.0.0.1:3000", false},
		{"release", "http://127.8.9.1", false},
		{"release", "http://[::1]:5173", false},
		{"release", "http://0.0.0.0:5173", false},
		{"release", "localhost:5173", false},
		{"release", "https://studsphere.com", true},
		{"release", "https://studsphere.com/", true},
		{"release", "https://localhost.studsphere.com", true},
		{"debug", "http://localhost:5173", true},
		{"debug", "", true},
		{"test", "http://127.0.0.1", true},
	} {
		if got := inviteFrontendUsable(c.mode, c.url); got != c.want {
			t.Errorf("inviteFrontendUsable(%q, %q) = %v, want %v", c.mode, c.url, got, c.want)
		}
	}
}
