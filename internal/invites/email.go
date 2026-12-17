package invites

import (
	"html"
	"strings"
	"unicode"
)

const maxFirstNameRunes = 60

// cleanName makes a stored first name safe for a mail header: control
// characters (CR and LF above all) become spaces and the length is capped.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return ' '
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if runes := []rune(name); len(runes) > maxFirstNameRunes {
		name = strings.TrimSpace(string(runes[:maxFirstNameRunes]))
	}
	if name == "" {
		return "A friend"
	}
	return name
}

// buildEmail renders the invite mail. The result is a complete document, so
// the mail worker sends it as is and adds none of its remote images.
func buildEmail(firstName, note, link, optOutURL string) (subject, body string) {
	name := cleanName(firstName)
	subject = name + " invited you to StudSphere"

	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html>
<html lang="en">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"></head>
<body style="margin:0;padding:24px 12px;background:#f9fbfb;font-family:Helvetica,Arial,sans-serif;color:#374151;">
<div style="max-width:540px;margin:0 auto;background:#ffffff;border:1px solid #eaeaea;border-radius:12px;padding:32px 28px;font-size:16px;line-height:1.6;">
<h1 style="margin:0 0 16px;font-size:22px;font-weight:600;color:#111827;">`)
	b.WriteString(e(subject))
	b.WriteString(`</h1>
<p>`)
	b.WriteString(e(name))
	b.WriteString(` thinks you might like StudSphere, a place to find colleges, courses and scholarships in Nepal.</p>
`)
	if note != "" {
		b.WriteString(`<p style="margin-bottom:6px;">They added this note:</p>
<blockquote style="margin:0 0 16px;padding:10px 14px;border-left:3px solid #2563eb;background:#f3f4f6;">`)
		b.WriteString(strings.ReplaceAll(e(note), "\n", "<br>"))
		b.WriteString(`</blockquote>
`)
	}
	b.WriteString(`<p style="text-align:center;margin:28px 0;"><a href="`)
	b.WriteString(e(link))
	b.WriteString(`" style="display:inline-block;background:#2563eb;color:#ffffff;font-weight:600;padding:12px 26px;border-radius:10px;text-decoration:none;">Join StudSphere</a></p>
<p style="font-size:13px;color:#6b7280;word-break:break-all;">If the button does not work, open this link:<br>`)
	b.WriteString(e(link))
	b.WriteString(`</p>
<hr style="border:none;border-top:1px solid #f3f4f6;margin:24px 0 16px;">
<p style="font-size:13px;color:#6b7280;">You received this email because a StudSphere student entered your address to invite you. If you sign up through this link, they may earn a referral reward. If you do not want invite emails from StudSphere, <a href="`)
	b.WriteString(e(optOutURL))
	b.WriteString(`" style="color:#2563eb;">opt out here</a>.</p>
</div>
</body>
</html>`)
	return subject, b.String()
}
