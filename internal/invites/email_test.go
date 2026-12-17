package invites

import (
	"strings"
	"testing"
)

func TestEmailSubjectStripsHeaderInjection(t *testing.T) {
	subject, html := buildEmail("Evil\r\nBcc: x@y.z<script>", "", "https://s.test/r/ABC", "https://s.test/invite/opt-out?token=t")
	if strings.ContainsAny(subject, "\r\n") {
		t.Fatalf("subject has CR/LF: %q", subject)
	}
	if !strings.HasSuffix(subject, " invited you to StudSphere") {
		t.Fatalf("subject = %q", subject)
	}
	if strings.Contains(strings.ToLower(html), "<script") {
		t.Fatalf("html contains <script>: %s", html)
	}
}

func TestEmailSubject(t *testing.T) {
	for name, want := range map[string]string{
		"Asha": "Asha invited you to StudSphere",
		"":     "A friend invited you to StudSphere",
		" \n ": "A friend invited you to StudSphere",
	} {
		if got, _ := buildEmail(name, "", "l", "o"); got != want {
			t.Errorf("buildEmail(%q) subject = %q, want %q", name, got, want)
		}
	}
}

func TestEmailNoteIsEscaped(t *testing.T) {
	_, html := buildEmail("Asha", `"><img src=x>`, "https://s.test/r/ABC", "https://s.test/invite/opt-out?token=t")
	if strings.Contains(html, "<img") {
		t.Fatalf("raw markup from note, or a tracking image: %s", html)
	}
	if !strings.Contains(html, "&#34;&gt;&lt;img src=x&gt;") {
		t.Fatalf("escaped note missing: %s", html)
	}
}

func TestEmailContainsLinkAndOptOut(t *testing.T) {
	_, html := buildEmail("Asha", "", "https://s.test/r/ABC", "https://s.test/invite/opt-out?token=abc")
	for _, want := range []string{`href="https://s.test/r/ABC"`, "/invite/opt-out?token=abc", "<!DOCTYPE html>"} {
		if !strings.Contains(html, want) {
			t.Errorf("html missing %q", want)
		}
	}
	if strings.Contains(html, "<blockquote") {
		t.Error("empty note rendered a quote")
	}
}

func TestEmailFirstNameAllowlist(t *testing.T) {
	for _, bad := range []string{
		"Security alert: verify at studsphere-login.com",
		"https://evil.test/x",
		"studsphere-login.com",
		"Asha\u202egro.live",
		"Asha\u200b",
		"Asha\nBcc",
		"<b>Asha</b>",
		"Asha123",
		"---",
	} {
		subject, body := buildEmail(bad, "", "https://s.test/r/ABC", "https://s.test/o")
		if subject != "A friend invited you to StudSphere" {
			t.Errorf("%q: subject = %q", bad, subject)
		}
		for _, leak := range []string{"evil.test", "studsphere-login", "\u202e", "gro.live"} {
			if strings.Contains(body, leak) {
				t.Errorf("%q: body contains %q", bad, leak)
			}
		}
	}
	for in, want := range map[string]string{
		"\u0906\u0936\u093e":    "\u0906\u0936\u093e",
		"O'Neil":                "O&#39;Neil",
		"Anne-Marie":            "Anne-Marie",
		"  Ram   Bahadur ":      "Ram Bahadur",
		strings.Repeat("a", 45): strings.Repeat("a", 30),
	} {
		subject, body := buildEmail(in, "", "l", "o")
		if strings.HasPrefix(subject, "A friend") || !strings.Contains(body, want+" thinks you might like") {
			t.Errorf("%q: subject %q, body lacks %q", in, subject, want)
		}
	}
}
