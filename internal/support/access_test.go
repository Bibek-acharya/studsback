package support

import "testing"

func TestPlatformAdminRoles(t *testing.T) {
	has := map[string]bool{}
	for _, r := range PlatformAdminRoles() {
		has[r] = true
	}
	for _, want := range []string{"admin", "super_admin"} {
		if !has[want] {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"scholarship_provider", "institution"} {
		if has[bad] {
			t.Errorf("must not contain %q", bad)
		}
	}
}
