package invites

import "testing"

func TestNoteHasLink(t *testing.T) {
	refused := []string{
		"see http://evil.example", "HTTPS://EVIL", "http:evil", "https: x", "ftp://files", "steam://run",
		"write to mailto:someone", "MailTo:x", "go to www.evil", "WWW.EVIL",
		"log in at studsphere-login.com today", "foo.com.np", "bit.ly/x", "Evil.COM", "x.xn--p1ai", "пример.рф",
		"visit 192.168.1.1 now", "8.8.8.8/login",
		"evil．com", "ｅｖｉｌ.ｃｏｍ", "evil。com", "evil｡com", "evil․com",
		"evil​.com", "evil.‍com", "evil.c­om", "evil.⁠com", "evil.c️om", "evil.c͏om",
		"ht​tp://x", "ｗｗｗ．evil", "１９２.168.1.1",
	}
	for _, note := range refused {
		if !noteHasLink(note) {
			t.Errorf("allowed %q", note)
		}
	}
	allowed := []string{
		"", "Hey! I use this for past papers.", "Join me. It helps", "I scored 3.5 GPA",
		"Great site...try it", "e.g. past papers", "Class of 2.0", "line one.\nLine two", "Note: see you at 10:30",
		"awesome", "नमस्ते! यो धेरै राम्रो छ।", "यसमा पुराना प्रश्नपत्र छन्। हेर त", "👩‍🎓 join me",
	}
	for _, note := range allowed {
		if noteHasLink(note) {
			t.Errorf("refused %q", note)
		}
	}
}
