package invites

import "testing"

func TestResolveSecret(t *testing.T) {
	for _, c := range []struct {
		name, invite, jwt, want string
		ok                      bool
	}{
		{"invite secret wins", "inv", "jwt", "inv", true},
		{"falls back to jwt", "", "jwt", "jwt", true},
		{"blank invite secret falls back", "  ", "jwt", "jwt", true},
		{"invite secret with default jwt", "inv", "your-secret-key", "inv", true},
		{"both empty", "", "", "", false},
		{"blank jwt", "", "   ", "", false},
		{"default jwt", "", "your-secret-key", "", false},
		{"invite secret set to the default", "your-secret-key", "jwt", "", false},
	} {
		got, ok := ResolveSecret(c.invite, c.jwt)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: ResolveSecret(%q, %q) = %q, %v; want %q, %v", c.name, c.invite, c.jwt, got, ok, c.want, c.ok)
		}
	}
}
