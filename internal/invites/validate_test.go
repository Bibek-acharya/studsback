package invites

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseAddresses(t *testing.T) {
	valid, invalid := ParseAddresses([]string{" A@x.com, a@X.com; b@y.org nope", "c@z.io"})
	if want := []string{"a@x.com", "b@y.org", "c@z.io"}; !reflect.DeepEqual(valid, want) {
		t.Errorf("valid = %v, want %v", valid, want)
	}
	if want := []string{"nope"}; !reflect.DeepEqual(invalid, want) {
		t.Errorf("invalid = %v, want %v", invalid, want)
	}
}

func TestParseAddressesDedupesInvalidAndSplitsLines(t *testing.T) {
	valid, invalid := ParseAddresses([]string{"nope,nope;\r\n\tz@x.com\nbad@", "nope"})
	if want := []string{"z@x.com"}; !reflect.DeepEqual(valid, want) {
		t.Errorf("valid = %v, want %v", valid, want)
	}
	if want := []string{"nope", "bad@"}; !reflect.DeepEqual(invalid, want) {
		t.Errorf("invalid = %v, want %v", invalid, want)
	}
}

func TestParseAddressesEmpty(t *testing.T) {
	valid, invalid := ParseAddresses([]string{"", " ,; "})
	if len(valid) != 0 || len(invalid) != 0 {
		t.Errorf("got %v / %v, want empty", valid, invalid)
	}
}

func TestNormalizeEmail(t *testing.T) {
	for in, want := range map[string]string{
		"  Foo.Bar+tag@Example.COM ": "foo.bar+tag@example.com",
		"a@sub.example.np":           "a@sub.example.np",
	} {
		if got, ok := NormalizeEmail(in); !ok || got != want {
			t.Errorf("NormalizeEmail(%q) = %q, %v; want %q, true", in, got, ok, want)
		}
	}
}

func TestNormalizeEmailRejects(t *testing.T) {
	long := strings.Repeat("a", 64) + "@" + strings.Repeat("b", 187) + ".com"
	for _, in := range []string{
		"", "   ", "nope", "Name <a@b.com>", "<a@b.com>", "a@b.com (Name)", "a@b", "a@.com", "a@b..com", "a@b.com.",
		"a@[1.2.3.4]", "a@b.com, c@d.com", long,
		"a@b.com\n", "a@b.com\r\n", "\ra@b.com", "a@b.com\r\nBcc: c@d.com",
	} {
		if got, ok := NormalizeEmail(in); ok {
			t.Errorf("NormalizeEmail(%q) = %q, true; want rejection", in, got)
		}
	}
}

func TestNormalizeEmailLengthBoundary(t *testing.T) {
	ok254 := strings.Repeat("a", 64) + "@" + strings.Repeat("b", 185) + ".com"
	if len(ok254) != 254 {
		t.Fatalf("fixture length %d", len(ok254))
	}
	if _, ok := NormalizeEmail(ok254); !ok {
		t.Error("254-char address rejected")
	}
}

// Alternate spellings of one mailbox would otherwise get their own dedupe key
// and EmailHash, and so slip past a suppression.
func TestNormalizeEmailRejectsNonASCII(t *testing.T) {
	for _, in := range []string{
		"victim@exam​ple.com",
		"vic​tim@example.com",
		"victim@ｅxample.com",
		"victim@mail.example。co.uk",
		"josé@example.com",
		"josé@example.com",
		"a@bücher.de",
		"vic‮tim@example.com",
		"Kim@example.com", // Kelvin sign: ToLower would fold it to ASCII k
		"vic\x01tim@example.com",
		"vic\x7ftim@example.com",
	} {
		if got, ok := NormalizeEmail(in); ok {
			t.Errorf("NormalizeEmail(%+q) = %+q, true; want rejection", in, got)
		}
	}
}

func TestNormalizeEmailPunycode(t *testing.T) {
	if got, ok := NormalizeEmail("a@xn--bcher-kva.de"); !ok || got != "a@xn--bcher-kva.de" {
		t.Errorf("punycode address = %q, %v; want valid", got, ok)
	}
}
