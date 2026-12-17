package invites

import (
	"net/mail"
	"strings"
	"unicode"
)

const maxEmailLen = 254

// NormalizeEmail trims and lowercases s and reports whether it is a single
// bare address with a dotted domain.
func NormalizeEmail(s string) (string, bool) {
	// Before trimming: TrimSpace would silently drop a trailing CR or LF.
	if strings.ContainsAny(s, "\r\n") {
		return "", false
	}
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxEmailLen {
		return "", false
	}
	// Printable ASCII only: Unicode look-alikes, invisible characters and
	// normalization forms would give one mailbox several keys. Checked before
	// ToLower, which folds some non-ASCII letters to ASCII.
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return "", false
		}
	}
	s = strings.ToLower(s)
	addr, err := mail.ParseAddress(s)
	// Anything ParseAddress had to rewrite (display name, angle brackets,
	// comments, quoting) is not a bare address.
	if err != nil || addr.Address != s {
		return "", false
	}
	domain := s[strings.LastIndexByte(s, '@')+1:]
	if strings.ContainsAny(domain, "[]") {
		return "", false
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return "", false
	}
	for _, label := range labels {
		if label == "" {
			return "", false
		}
	}
	return s, true
}

// ParseAddresses splits every entry on whitespace, commas and semicolons and
// sorts the pieces into normalized valid addresses and invalid pieces as
// typed. Both lists are de-duplicated and keep first-seen order.
func ParseAddresses(raw []string) (valid []string, invalid []string) {
	seenValid := map[string]bool{}
	seenInvalid := map[string]bool{}
	for _, entry := range raw {
		pieces := strings.FieldsFunc(entry, func(r rune) bool {
			return r == ',' || r == ';' || unicode.IsSpace(r)
		})
		for _, piece := range pieces {
			if email, ok := NormalizeEmail(piece); ok {
				if !seenValid[email] {
					seenValid[email] = true
					valid = append(valid, email)
				}
			} else if !seenInvalid[piece] {
				seenInvalid[piece] = true
				invalid = append(invalid, piece)
			}
		}
	}
	return valid, invalid
}
