package invites

import "testing"

func TestMailboxKey(t *testing.T) {
	for in, want := range map[string]string{
		"victim@gmail.com":          "victim@gmail.com",
		"victim+1@gmail.com":        "victim@gmail.com",
		"v.ictim@googlemail.com":    "victim@gmail.com",
		"v.i.c.tim+a.b+c@gmail.com": "victim@gmail.com",
		"v.ictim@x.com":             "v.ictim@x.com",
		"v.ictim+tag@x.com":         "v.ictim@x.com",
		"a@sub.gmail.com.np":        "a@sub.gmail.com.np",
		"+tag@x.com":                "+tag@x.com",
	} {
		if got := MailboxKey(in); got != want {
			t.Errorf("MailboxKey(%q) = %q, want %q", in, got, want)
		}
	}
}
