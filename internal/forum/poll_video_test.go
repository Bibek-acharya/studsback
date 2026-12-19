package forum

import (
	"fmt"
	"strings"
	"testing"
)

func TestNormalizePoll(t *testing.T) {
	got, err := normalizePoll([]string{" Yes ", "No", "", "  "})
	if err != nil || fmt.Sprint(got) != "[Yes No]" {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := normalizePoll(nil); err != nil || len(got) != 0 {
		t.Fatalf("nil options = %v, %v; want none", got, err)
	}
	if _, err := normalizePoll([]string{"only one"}); err != errPollOptions {
		t.Fatalf("one option: %v", err)
	}
	if _, err := normalizePoll([]string{"a", "b", "c", "d", "e", "f"}); err != errPollOptions {
		t.Fatalf("six options: %v", err)
	}
	if _, err := normalizePoll([]string{"a", strings.Repeat("x", 151)}); err != errPollOptionLong {
		t.Fatalf("long option: %v", err)
	}
	if _, err := normalizePoll([]string{"same", "Same"}); err != errPollOptions {
		t.Fatalf("duplicates collapse below two: %v", err)
	}
}

func TestDraftKeepsVideoAndPollAndPublishesThem(t *testing.T) {
	e := newMeEnv(t)
	code, d := e.student("POST", "/me/drafts", map[string]any{
		"title": "Which stream?", "video_url": "/uploads/forum/v.mp4", "poll_options": []string{"Science", "Management", " "},
	})
	if code != 201 || d["video_url"] != "/uploads/forum/v.mp4" || fmt.Sprint(d["poll_options"]) != "[Science Management]" {
		t.Fatalf("create draft: %d %v", code, d)
	}
	code, post := e.student("POST", fmt.Sprintf("/me/drafts/%d/publish", int(d["id"].(float64))), nil)
	if code != 201 {
		t.Fatalf("publish: %d %v", code, post)
	}
	if post["video_url"] != "/uploads/forum/v.mp4" || post["is_poll"] != true {
		t.Fatalf("published post lost its media: %v", post)
	}
	if opts, _ := post["poll_options"].(string); opts != `["Science","Management"]` {
		t.Fatalf("poll_options = %q", opts)
	}
}

func TestDraftRejectsABadPoll(t *testing.T) {
	e := newMeEnv(t)
	for _, opts := range [][]string{{"one", ""}, {"a", "b", "c", "d", "e", "f"}} {
		if code, _ := e.student("POST", "/me/drafts", map[string]any{"title": "poll", "poll_options": opts}); code != 400 {
			t.Errorf("%v -> %d, want 400", opts, code)
		}
	}
}

func TestCreatePostValidatesAndFlagsPolls(t *testing.T) {
	e := newMeEnv(t)
	if code, _ := e.student("POST", "/posts", map[string]any{"title": "bad poll", "category": "General", "poll_options": []string{"solo"}, "is_poll": true}); code != 400 {
		t.Fatalf("one-option poll: %d, want 400", code)
	}
	code, p := e.student("POST", "/posts", map[string]any{"title": "good poll", "category": "General", "poll_options": []string{"A", "B"}})
	if code != 201 || p["is_poll"] != true {
		t.Fatalf("good poll: %d %v", code, p)
	}
	code, p = e.student("POST", "/posts", map[string]any{"title": "plain", "category": "General"})
	if code != 201 || p["is_poll"] != false {
		t.Fatalf("plain post: %d %v", code, p)
	}
}

func TestDraftVideoIsKeptAliveAndCleanedUp(t *testing.T) {
	e := newMeEnv(t)
	var deleted []string
	e.svc.deleteObject = func(key string) error { deleted = append(deleted, key); return nil }
	d := ForumDraft{UserID: 1, Title: "clip", VideoURL: "/uploads/forum/old.mp4"}
	e.db.Create(&d)
	if ref, err := NewRepository(e.db).MediaReferenced("forum/old.mp4"); err != nil || !ref {
		t.Fatalf("draft video not referenced: %v %v", ref, err)
	}
	code, _ := e.student("PUT", fmt.Sprintf("/me/drafts/%d", d.ID), map[string]any{"title": "clip", "video_url": "/uploads/forum/new.mp4"})
	if code != 200 || fmt.Sprint(deleted) != "[forum/old.mp4]" {
		t.Fatalf("replace: code %d, deleted %v", code, deleted)
	}
	deleted = nil
	if code, _ := e.student("DELETE", fmt.Sprintf("/me/drafts/%d", d.ID), nil); code != 200 || fmt.Sprint(deleted) != "[forum/new.mp4]" {
		t.Fatalf("delete: code %d, deleted %v", code, deleted)
	}
}

func TestFeedFiltersByExactTag(t *testing.T) {
	e := newMeEnv(t)
	mk := func(title string, tags ...string) {
		e.db.Create(&ForumPost{UserID: 1, CommunityID: e.general.ID, Category: "General", Title: title, Content: "c", Tags: tags})
	}
	mk("has neb", "neb", "chem")
	mk("has nebula", "nebula")
	mk("no tags")
	got := func(query string) []string {
		_, data := e.student("GET", "/posts?"+query, nil)
		return titles(data)
	}
	if r := got("tag=neb"); fmt.Sprint(r) != "[has neb]" {
		t.Fatalf("tag=neb -> %v, want only the exact tag", r)
	}
	if r := got("tag=%23NEB"); fmt.Sprint(r) != "[has neb]" {
		t.Fatalf("tag=#NEB -> %v, want the normalised match", r)
	}
	if r := got("tag=%25"); len(r) != 0 {
		t.Fatalf("a wildcard matched %v", r)
	}
	if r := got(""); len(r) != 3 {
		t.Fatalf("no tag filter -> %v, want everything", r)
	}
}

func TestMyPostsCarryPollResultsAndMyVote(t *testing.T) {
	e := newMeEnv(t)
	p := ForumPost{UserID: 1, CommunityID: e.general.ID, Category: "General", Title: "Which stream?", Content: "c", IsPoll: true, PollOptions: `["Science","Mgmt"]`}
	e.db.Create(&p)
	e.db.Create(&ForumPollVote{PostID: p.ID, UserID: 1, OptionIdx: 1})
	e.db.Create(&ForumPollVote{PostID: p.ID, UserID: 2, OptionIdx: 1})
	e.db.Create(&ForumPollVote{PostID: p.ID, UserID: 3, OptionIdx: 0})
	_, data := e.student("GET", "/me/posts", nil)
	posts := data["posts"].([]any)
	got := posts[0].(map[string]any)
	if got["total_votes"] != float64(3) || got["voted_option"] != float64(1) {
		t.Fatalf("poll state = total %v voted %v, want 3 and 1", got["total_votes"], got["voted_option"])
	}
	results := got["poll_results"].(map[string]any)
	if results["1"] != float64(2) || results["0"] != float64(1) {
		t.Fatalf("poll_results = %v", results)
	}
}
