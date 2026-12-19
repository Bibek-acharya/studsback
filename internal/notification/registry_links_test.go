package notification

import (
	"reflect"
	"sort"
	"testing"
)

// studentRegistryLinks is the sorted set of distinct non-empty LinkTpl values
// across ALL entries in Registry (not only user-recipient events), so it is a
// superset of what students actually receive, by design.
//
// When this test fails, also update:
//   - resolveStudentRoute in studsnew/features/notifications/routes.ts
//   - STUDENT_REGISTRY_LINKS in studsnew/features/notifications/studentLinks.fixture.ts
var studentRegistryLinks = []string{
	"/campus-forum",
	"/campus-forum?post={{.post_id}}",
	"/careers",
	"/followers",
	"/messages/{{.conversation_id}}",
	"/projectshiksha",
	"/reviews",
	"/scholarship-pay/{{.slug}}",
	"/user/calendar",
	"/user/counselling",
	"/user/dashboard",
	"/user/dashboard/admit-card",
	"/user/dashboard/applications",
	"/user/dashboard/bookmarks",
	"/user/dashboard/calendar",
	"/user/dashboard/coins",
	"/user/dashboard/faq",
	"/user/dashboard/referral",
	"/user/dashboard/resources",
	"/user/inquiries",
	"/user/security",
	"/user/settings",
	"{{.link}}",
}

func TestRegistryLinksMatchStudentResolverList(t *testing.T) {
	seen := map[string]bool{}
	for _, def := range Registry {
		if def.LinkTpl != "" {
			seen[def.LinkTpl] = true
		}
	}
	got := make([]string, 0, len(seen))
	for l := range seen {
		got = append(got, l)
	}
	sort.Strings(got)

	dup := map[string]bool{}
	for _, l := range studentRegistryLinks {
		if dup[l] {
			t.Errorf("duplicate entry in studentRegistryLinks: %q", l)
		}
		dup[l] = true
	}

	if !reflect.DeepEqual(got, studentRegistryLinks) {
		t.Fatalf("registry LinkTpl set changed.\n got: %#v\nwant: %#v\n"+
			"Update resolveStudentRoute in studsnew/features/notifications/routes.ts and "+
			"STUDENT_REGISTRY_LINKS in studsnew/features/notifications/studentLinks.fixture.ts, "+
			"then update studentRegistryLinks in this file.", got, studentRegistryLinks)
	}
}
