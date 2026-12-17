package invites

import "strings"

// MailboxKey maps an address already passed through NormalizeEmail to the
// mailbox it is delivered to, for dedupe, suppression and per-mailbox caps:
// a +tag is dropped everywhere, and Gmail additionally ignores dots and serves
// googlemail.com. Mail is still sent to the address as typed.
func MailboxKey(normalized string) string {
	at := strings.LastIndexByte(normalized, '@')
	if at < 0 {
		return normalized
	}
	local, domain := normalized[:at], normalized[at+1:]
	if i := strings.IndexByte(local, '+'); i > 0 {
		local = local[:i]
	}
	if domain == "gmail.com" || domain == "googlemail.com" {
		domain = "gmail.com"
		if undotted := strings.ReplaceAll(local, ".", ""); undotted != "" {
			local = undotted
		}
	}
	return local + "@" + domain
}
