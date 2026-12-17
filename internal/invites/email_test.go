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
