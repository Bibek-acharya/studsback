package support

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeStore struct {
	puts    map[string][]byte
	deletes []string
	opens   int
	closes  int
}

// closingReader records Close so tests can prove the handler releases the object.
type closingReader struct {
	*bytes.Reader
	f *fakeStore
}

func (c closingReader) Close() error { c.f.closes++; return nil }

func (f *fakeStore) Put(key string, data []byte, _ string) error {
	if f.puts == nil {
		f.puts = map[string][]byte{}
	}
	f.puts[key] = data
	return nil
}
func (f *fakeStore) Open(key string) (io.ReadCloser, error) {
	f.opens++
	return closingReader{bytes.NewReader(f.puts[key]), f}, nil
}
func (f *fakeStore) Delete(key string) error { f.deletes = append(f.deletes, key); return nil }

func setup(t *testing.T, roleAllows bool) (*gin.Engine, *Service, *fakeStore, int64) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	svc, _ := newTestService(t)
	h := NewHandler(svc)
	fs := &fakeStore{}
	h.store = fs
	authMW := func(c *gin.Context) {
		uid := uint(1)
		if v := c.GetHeader("X-User"); v == "2" {
			uid = 2
		}
		role := "student"
		if v := c.GetHeader("X-Role"); v != "" {
			role = v
		}
		c.Set("user_id", uid)
		c.Set("user_role", role)
		c.Set("provider_id", uint(77))
		c.Next()
	}
	roleMW := func(c *gin.Context) {
		if !roleAllows {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}
	r := gin.New()
	RegisterRoutes(r, authMW, roleMW, h)
	return r, svc, fs, 0
}

func multipartBody(t *testing.T, fields map[string]string, fname string, file []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if fname != "" {
		fw, _ := w.CreateFormFile("attachment", fname)
		_, _ = fw.Write(file)
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

var okFields = map[string]string{"topic": "account", "subject": "Cannot log in", "message": "I cannot log in to my account"}

func do(r *gin.Engine, method, path string, body io.Reader, ctype, user string) *httptest.ResponseRecorder {
	return doAs(r, method, path, body, ctype, user, "")
}

func doAs(r *gin.Engine, method, path string, body io.Reader, ctype, user, role string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	if role != "" {
		req.Header.Set("X-Role", role)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if user != "" {
		req.Header.Set("X-User", user)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func postTicket(t *testing.T, r *gin.Engine, fname string, file []byte) *httptest.ResponseRecorder {
	b, ct := multipartBody(t, okFields, fname, file)
	return do(r, "POST", "/api/v1/support/tickets", b, ct, "")
}

type ticketResp struct {
	Data TicketDetail `json:"data"`
}

func TestCreateTicketMultipartReturns201WithCode(t *testing.T) {
	r, _, fs, _ := setup(t, true)
	w := postTicket(t, r, "a.png", []byte("png-bytes"))
	if w.Code != 201 {
		t.Fatalf("code %d: %s", w.Code, w.Body)
	}
	var resp ticketResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if !strings.HasPrefix(resp.Data.Code, "SS-") || len(resp.Data.Messages) != 1 || !resp.Data.Messages[0].HasAttachment {
		t.Fatalf("bad body: %s", w.Body)
	}
	if len(fs.puts) != 1 {
		t.Fatalf("puts %d", len(fs.puts))
	}
	for k := range fs.puts {
		if !strings.HasPrefix(k, "support/1/") || !strings.HasSuffix(k, "-a.png") {
			t.Fatalf("key %q", k)
		}
	}
}

func TestCreateRejects6MBAttachmentAndBadExtension(t *testing.T) {
	r, svc, fs, _ := setup(t, true)
	for name, tc := range map[string]struct {
		fname string
		size  int
		code  int
	}{"too big": {"a.png", 6 << 20, 413}, "just over 5MB": {"a.pdf", 5<<20 + 1, 413}, "bad ext": {"a.exe", 10, 400}} {
		w := postTicket(t, r, tc.fname, make([]byte, tc.size))
		if w.Code != tc.code {
			t.Fatalf("%s: code %d", name, w.Code)
		}
	}
	if len(fs.puts) != 0 || len(fs.deletes) != 0 {
		t.Fatal("store must not be called")
	}
	l, _ := svc.List(1, "")
	if len(l) != 0 {
		t.Fatalf("tickets created: %d", len(l))
	}
}

func TestCreateFailureDeletesUploadedObject(t *testing.T) {
	r, _, fs, _ := setup(t, true)
	b, ct := multipartBody(t, map[string]string{"topic": "nope", "subject": "Cannot log in", "message": "I cannot log in to my account"}, "a.png", []byte("x"))
	w := do(r, "POST", "/api/v1/support/tickets", b, ct, "")
	if w.Code != 400 {
		t.Fatalf("code %d", w.Code)
	}
	if len(fs.puts) != 1 || len(fs.deletes) != 1 {
		t.Fatalf("puts %d deletes %d", len(fs.puts), len(fs.deletes))
	}
}

func TestGetOtherUsersTicketReturns404(t *testing.T) {
	r, svc, _, _ := setup(t, true)
	d := mk(t, svc, 1)
	if w := do(r, "GET", "/api/v1/support/tickets/1", nil, "", "2"); w.Code != 404 {
		t.Fatalf("other: %d", w.Code)
	}
	if w := do(r, "GET", "/api/v1/support/tickets/1", nil, "", ""); w.Code != 200 {
		t.Fatalf("owner: %d", w.Code)
	}
	_ = d
}

func TestAttachmentDownloadOtherUserReturns404(t *testing.T) {
	r, _, fs, _ := setup(t, true)
	w := postTicket(t, r, "a.png", []byte("png-bytes"))
	var resp ticketResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	path := "/api/v1/support/tickets/1/messages/" + itoa(resp.Data.Messages[0].ID) + "/attachment"
	if w := do(r, "GET", path, nil, "", "2"); w.Code != 404 {
		t.Fatalf("other: %d", w.Code)
	}
	if fs.opens != 0 {
		t.Fatal("store opened for non-owner")
	}
	w = do(r, "GET", path, nil, "", "")
	if w.Code != 200 || w.Body.String() != "png-bytes" || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("owner: %d %q %q", w.Code, w.Body, w.Header().Get("Content-Type"))
	}
}

func itoa(u uint) string { return strconv.Itoa(int(u)) }

func TestReplyResolvedReturns409(t *testing.T) {
	r, svc, _, _ := setup(t, true)
	d := mk(t, svc, 1)
	if err := svc.SetStatus(context.Background(), d.ID, StatusResolved); err != nil {
		t.Fatal(err)
	}
	w := do(r, "POST", "/api/v1/support/tickets/1/messages", strings.NewReader(`{"body":"hello again"}`), "application/json", "")
	if w.Code != 409 {
		t.Fatalf("code %d", w.Code)
	}
}

func TestRateLimitedReturns429(t *testing.T) {
	r, _, _, _ := setup(t, true)
	for i := 0; i < 5; i++ {
		if w := postTicket(t, r, "", nil); w.Code != 201 {
			t.Fatalf("ticket %d: %d", i, w.Code)
		}
	}
	if w := postTicket(t, r, "", nil); w.Code != 429 {
		t.Fatalf("6th: %d", w.Code)
	}
}

func TestAdminStatusRouteRequiresRole(t *testing.T) {
	r, svc, _, _ := setup(t, false)
	mk(t, svc, 1)
	w := do(r, "PUT", "/api/v1/admin/support/tickets/1/status", strings.NewReader(`{"status":"resolved"}`), "application/json", "")
	if w.Code != 403 {
		t.Fatalf("code %d", w.Code)
	}
	d, _ := svc.Get(1, 1)
	if d.Status == StatusResolved {
		t.Fatal("status changed")
	}
	r2, svc2, _, _ := setup(t, true)
	mk(t, svc2, 1)
	if w := do(r2, "PUT", "/api/v1/admin/support/tickets/1/status", strings.NewReader(`{"status":"resolved"}`), "application/json", ""); w.Code != 200 {
		t.Fatalf("allowed: %d", w.Code)
	}
}
