package forum

import (
	"bytes"
	"context"
	"errors"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fakeAwarder struct {
	calls []uint
	err   error
}

func (f *fakeAwarder) GrantForumPost(_ context.Context, userID, postID uint) (int64, error) {
	f.calls = append(f.calls, postID)
	return 5, f.err
}

type meEnv struct {
	svc     *Service
	t       *testing.T
	db      *gorm.DB
	router  *gin.Engine
	general ForumCommunity
	closed  ForumCommunity
}

func newMeEnv(t *testing.T) *meEnv {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger:                                   logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	tables := []any{&User{}, &ForumCommunity{}, &ForumCommunityMember{}, &ForumPost{}, &ForumComment{}, &ForumVote{}, &ForumSave{}, &ForumPollVote{}, &ForumReport{}, &ForumNotInterested{}, &ForumDraft{}}
	if err := db.Migrator().DropTable(tables...); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(tables...); err != nil {
		t.Fatal(err)
	}
	e := &meEnv{t: t, db: db}
	e.general = ForumCommunity{Name: "General", IsGeneral: true}
	e.closed = ForumCommunity{Name: "Science"}
	db.Create(&e.general)
	db.Create(&e.closed)

	svc := NewService(NewRepository(db), nil)
	svc.deleteObject = func(string) error { return nil }
	e.svc = svc
	gin.SetMode(gin.TestMode)
	e.router = gin.New()
	auth := func(c *gin.Context) {
		id, _ := strconv.Atoi(c.GetHeader("X-User"))
		c.Set("user_id", uint(id))
		c.Set("user_role", c.GetHeader("X-Role"))
		c.Next()
	}
	RegisterRoutes(e.router, auth, func(c *gin.Context) { c.Next() }, NewHandler(svc))
	return e
}

func (e *meEnv) do(user int, role, method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, "/api/v1/forum"+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User", strconv.Itoa(user))
	req.Header.Set("X-Role", role)
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	data, _ := out["data"].(map[string]any)
	return w.Code, data
}

func (e *meEnv) student(method, path string, body any) (int, map[string]any) {
	return e.do(1, "student", method, path, body)
}

func (e *meEnv) post(user uint, title string, up, comments int) ForumPost {
	p := ForumPost{UserID: user, CommunityID: e.general.ID, Category: "General", Title: title, Content: "body", Upvotes: up, CommentCount: comments}
	if err := e.db.Create(&p).Error; err != nil {
		e.t.Fatal(err)
	}
	return p
}

func titles(data map[string]any) []string {
	out := []string{}
	posts, _ := data["posts"].([]any)
	for _, p := range posts {
		out = append(out, p.(map[string]any)["title"].(string))
	}
	return out
}

func TestMyPostsOnlyOwnEvenBehindNewerPosts(t *testing.T) {
	e := newMeEnv(t)
	e.post(1, "mine", 0, 0)
	for i := 0; i < 60; i++ {
		e.post(2, "theirs", 0, 0)
	}
	code, data := e.student("GET", "/me/posts", nil)
	if code != 200 || fmt.Sprint(titles(data)) != "[mine]" {
		t.Fatalf("code %d titles %v", code, titles(data))
	}
}

func TestMyPostsSearchSortFilterAndTotals(t *testing.T) {
	e := newMeEnv(t)
	e.post(1, "chemistry notes", 5, 1)
	e.post(1, "physics tips", 9, 0)
	e.post(1, "100% attendance", 1, 7)
	check := func(query, want string) {
		t.Helper()
		code, data := e.student("GET", "/me/posts"+query, nil)
		if code != 200 || fmt.Sprint(titles(data)) != want {
			t.Fatalf("%s: code %d titles %v want %s", query, code, titles(data), want)
		}
		if fmt.Sprint(data["totals"]) != "map[comments:8 posts:3 upvotes:15]" {
			t.Fatalf("%s: totals %v", query, data["totals"])
		}
	}
	check("?sort=upvoted", "[physics tips chemistry notes 100% attendance]")
	check("?sort=discussed", "[100% attendance chemistry notes physics tips]")
	check("?sort=newest", "[100% attendance physics tips chemistry notes]")
	check("?q=CHEM", "[chemistry notes]")
	check("?q=%25", "[100% attendance]")
	check(fmt.Sprintf("?community_id=%d", e.closed.ID), "[]")
}

func TestMyPostsPagination(t *testing.T) {
	e := newMeEnv(t)
	for i := 0; i < 25; i++ {
		e.post(1, "p", 0, 0)
	}
	_, first := e.student("GET", "/me/posts", nil)
	_, second := e.student("GET", "/me/posts?page=2", nil)
	if len(titles(first)) != 20 || first["has_more"] != true || len(titles(second)) != 5 || second["has_more"] != false {
		t.Fatalf("first %d %v second %d %v", len(titles(first)), first["has_more"], len(titles(second)), second["has_more"])
	}
}

func TestPostTypeAndTags(t *testing.T) {
	e := newMeEnv(t)
	e.db.Create(&User{ID: 1, FirstName: "A", LastName: "B"})
	code, data := e.student("POST", "/posts", map[string]any{"title": "How to revise", "post_type": "Question", "tags": []string{" NEB ", "#Chem", "neb"}})
	if code != 201 || data["post_type"] != "Question" || fmt.Sprint(data["tags"]) != "[neb chem]" {
		t.Fatalf("code %d data %v", code, data)
	}
	id := int(data["id"].(float64))
	code, data = e.student("PUT", fmt.Sprintf("/posts/%d", id), map[string]any{"post_type": "Tip", "tags": []string{}})
	if code != 200 || data["post_type"] != "Tip" || fmt.Sprint(data["tags"]) != "[]" {
		t.Fatalf("update: code %d data %v", code, data)
	}
	if code, _ = e.student("POST", "/posts", map[string]any{"title": "x", "post_type": "Spam"}); code != 400 {
		t.Fatalf("invalid type: %d", code)
	}
	if code, _ = e.student("POST", "/posts", map[string]any{"title": "x", "tags": []string{"a", "b", "c", "d", "e", "f"}}); code != 400 {
		t.Fatalf("six tags: %d", code)
	}
	code, data = e.student("POST", "/posts", map[string]any{"title": "plain"})
	if code != 201 || data["post_type"] != "Discussion" || fmt.Sprint(data["tags"]) != "[]" {
		t.Fatalf("defaults: code %d data %v", code, data)
	}
}

func TestDraftLifecycleAndOwnership(t *testing.T) {
	e := newMeEnv(t)
	code, draft := e.student("POST", "/me/drafts", map[string]any{"title": "secret plan", "tags": []string{"x"}})
	if code != 201 {
		t.Fatalf("create: %d", code)
	}
	path := fmt.Sprintf("/me/drafts/%d", int(draft["id"].(float64)))
	for _, c := range []struct{ method, path string }{{"PUT", path}, {"DELETE", path}, {"POST", path + "/publish"}} {
		if code, _ := e.do(2, "student", c.method, c.path, map[string]any{"title": "stolen"}); code != 404 {
			t.Fatalf("%s %s by another student: %d", c.method, c.path, code)
		}
	}
	_, other := e.do(2, "student", "GET", "/me/drafts", nil)
	if fmt.Sprint(other["drafts"]) != "[]" {
		t.Fatalf("another student sees %v", other["drafts"])
	}
	_, feed := e.student("GET", "/posts", nil)
	if len(titles(feed)) != 0 {
		t.Fatalf("draft leaked into feed: %v", titles(feed))
	}
	code, draft = e.student("PUT", path, map[string]any{"title": "renamed", "content": "new body"})
	if code != 200 || draft["title"] != "renamed" || draft["content"] != "new body" {
		t.Fatalf("update: %d %v", code, draft)
	}
	if code, _ := e.student("DELETE", path, nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	_, mine := e.student("GET", "/me/drafts", nil)
	if fmt.Sprint(mine["drafts"]) != "[]" {
		t.Fatalf("after delete %v", mine["drafts"])
	}
}

func TestDraftValidationAndLimit(t *testing.T) {
	e := newMeEnv(t)
	if code, _ := e.student("POST", "/me/drafts", map[string]any{"title": "   "}); code != 400 {
		t.Fatalf("blank title: %d", code)
	}
	for i := 0; i < 50; i++ {
		e.db.Create(&ForumDraft{UserID: 1, Title: "d"})
	}
	if code, _ := e.student("POST", "/me/drafts", map[string]any{"title": "one more"}); code != 409 {
		t.Fatalf("51st draft: %d", code)
	}
}

func TestPublishDraft(t *testing.T) {
	e := newMeEnv(t)
	short := ForumDraft{UserID: 1, Title: "abc"}
	locked := ForumDraft{UserID: 1, Title: "members only", CommunityID: e.closed.ID}
	ok := ForumDraft{UserID: 1, Title: "ready to go", Content: "text", PostType: "Tip", Tags: []string{"neb"}}
	e.db.Create(&short)
	e.db.Create(&locked)
	e.db.Create(&ok)
	if code, _ := e.student("POST", fmt.Sprintf("/me/drafts/%d/publish", short.ID), nil); code != 400 {
		t.Fatalf("short title: %d", code)
	}
	if code, _ := e.student("POST", fmt.Sprintf("/me/drafts/%d/publish", locked.ID), nil); code != 403 {
		t.Fatalf("unjoined community: %d", code)
	}
	code, data := e.student("POST", fmt.Sprintf("/me/drafts/%d/publish", ok.ID), nil)
	if code != 201 || data["title"] != "ready to go" || data["post_type"] != "Tip" || fmt.Sprint(data["tags"]) != "[neb]" {
		t.Fatalf("publish: %d %v", code, data)
	}
	if code, _ := e.student("POST", fmt.Sprintf("/me/drafts/%d/publish", ok.ID), nil); code != 404 {
		t.Fatalf("second publish: %d", code)
	}
}

func TestPublishDraftConcurrently(t *testing.T) {
	e := newMeEnv(t)
	d := ForumDraft{UserID: 1, Title: "only once"}
	e.db.Create(&d)
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], _ = e.student("POST", fmt.Sprintf("/me/drafts/%d/publish", d.ID), nil)
		}(i)
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		if c == http.StatusCreated {
			created++
		} else if c != 404 {
			t.Fatalf("unexpected status %d", c)
		}
	}
	var posts int64
	e.db.Model(&ForumPost{}).Count(&posts)
	if created != 1 || posts != 1 {
		t.Fatalf("created %d, posts %d", created, posts)
	}
}

func TestDeleteOwnComment(t *testing.T) {
	e := newMeEnv(t)
	p := e.post(2, "thread", 0, 3)
	root := ForumComment{PostID: p.ID, UserID: 1, Content: "mine"}
	e.db.Create(&root)
	e.db.Create(&ForumComment{PostID: p.ID, UserID: 2, Content: "reply", ParentID: &root.ID})
	e.db.Create(&ForumComment{PostID: p.ID, UserID: 2, Content: "unrelated"})
	path := fmt.Sprintf("/comments/%d", root.ID)
	if code, _ := e.do(2, "student", "DELETE", path, nil); code != 404 {
		t.Fatalf("non-author: %d", code)
	}
	code, data := e.student("DELETE", path, nil)
	if code != 200 || data["deleted_count"] != float64(2) {
		t.Fatalf("author: %d %v", code, data)
	}
	var after ForumPost
	e.db.First(&after, p.ID)
	if after.CommentCount != 1 {
		t.Fatalf("comment_count %d", after.CommentCount)
	}
}

func TestMeRoutesRefuseOtherAccountTypes(t *testing.T) {
	e := newMeEnv(t)
	d := ForumDraft{UserID: 1, Title: "student's"}
	e.db.Create(&d)
	paths := []struct{ method, path string }{
		{"GET", "/me/posts"}, {"GET", "/me/drafts"}, {"POST", "/me/drafts"},
		{"PUT", fmt.Sprintf("/me/drafts/%d", d.ID)}, {"DELETE", fmt.Sprintf("/me/drafts/%d", d.ID)},
		{"POST", fmt.Sprintf("/me/drafts/%d/publish", d.ID)}, {"DELETE", "/comments/1"},
	}
	for _, role := range []string{"institution", "scholarship_provider", ""} {
		for _, c := range paths {
			if code, _ := e.do(1, role, c.method, c.path, map[string]any{"title": "hello there"}); code != 403 {
				t.Errorf("%s %s as %q: %d", c.method, c.path, role, code)
			}
		}
	}
}

func TestDraftImageIsKeptAlive(t *testing.T) {
	e := newMeEnv(t)
	e.db.Create(&ForumDraft{UserID: 1, Title: "d", ImageURL: "/uploads/forum/a.jpg"})
	ref, err := NewRepository(e.db).MediaReferenced("forum/a.jpg")
	if err != nil || !ref {
		t.Fatalf("ref %v err %v", ref, err)
	}
}

func TestPublishingAwardsStudents(t *testing.T) {
	e := newMeEnv(t)
	f := &fakeAwarder{}
	e.svc.WithAwarder(f)
	code, data := e.student("POST", "/posts", map[string]any{"title": "paid post"})
	if code != 201 || data["coins_awarded"] != float64(5) {
		t.Fatalf("direct: %d %v", code, data)
	}
	_, draft := e.student("POST", "/me/drafts", map[string]any{"title": "paid draft"})
	if len(f.calls) != 1 {
		t.Fatalf("saving a draft called the awarder")
	}
	code, data = e.student("POST", fmt.Sprintf("/me/drafts/%d/publish", int(draft["id"].(float64))), nil)
	if code != 201 || data["coins_awarded"] != float64(5) || len(f.calls) != 2 {
		t.Fatalf("publish: %d %v calls %v", code, data, f.calls)
	}
	e.student("PUT", fmt.Sprintf("/posts/%d", int(data["id"].(float64))), map[string]any{"title": "edited"})
	if len(f.calls) != 2 {
		t.Fatalf("editing called the awarder")
	}
}

func TestPublishingDoesNotAwardOtherAccountTypes(t *testing.T) {
	e := newMeEnv(t)
	f := &fakeAwarder{}
	e.svc.WithAwarder(f)
	for _, role := range []string{"institution", "scholarship_provider", "admin", "superadmin", ""} {
		if code, _ := e.do(1, role, "POST", "/posts", map[string]any{"title": "post"}); code != 201 {
			t.Fatalf("%q: %d", role, code)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("awarder called %v", f.calls)
	}
}

func TestAwardFailureDoesNotFailThePublish(t *testing.T) {
	e := newMeEnv(t)
	e.svc.WithAwarder(&fakeAwarder{err: errors.New("ledger down")})
	code, data := e.student("POST", "/posts", map[string]any{"title": "still posts"})
	if code != 201 || data["coins_awarded"] != nil {
		t.Fatalf("%d %v", code, data)
	}
}

func TestReplacingDraftImageDeletesTheOldFile(t *testing.T) {
	e := newMeEnv(t)
	var deleted []string
	e.svc.deleteObject = func(key string) error { deleted = append(deleted, key); return nil }
	d := ForumDraft{UserID: 1, Title: "with image", ImageURL: "/uploads/forum/old.jpg"}
	e.db.Create(&d)
	code, _ := e.student("PUT", fmt.Sprintf("/me/drafts/%d", d.ID), map[string]any{"title": "with image", "image_url": "/uploads/forum/new.jpg"})
	if code != 200 || fmt.Sprint(deleted) != "[forum/old.jpg]" {
		t.Fatalf("code %d, deleted %v", code, deleted)
	}
}
