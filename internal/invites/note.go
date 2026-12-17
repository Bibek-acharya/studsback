package invites

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// linkPattern matches what a mail client may turn into a link: a scheme,
// "www.", a domain with a letters-only TLD, or an IPv4 address.
var linkPattern = regexp.MustCompile(`https?:|mailto:|[a-z][a-z0-9+.-]*://|(^|[^\p{L}\p{N}])www\.|[\p{L}\p{N}\p{M}]\.\p{L}{2,}|\d{1,3}(\.\d{1,3}){3}`)

// noteHasLink reports whether a note could carry a clickable link into mail
// sent from our domain. It checks a normalised copy, so compatibility forms,
// the ideographic full stop and invisible characters do not hide one.
func noteHasLink(note string) bool {
	visible := strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			return -1
		}
		return r
	}, note)
	folded := strings.ReplaceAll(norm.NFKC.String(visible), "。", ".")
	return linkPattern.MatchString(strings.ToLower(folded))
}
