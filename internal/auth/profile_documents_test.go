package auth

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fakeDocStore struct {
	objects map[string][]byte
	removed []string
	saveErr error
	n       int
}

func (f *fakeDocStore) save(header *multipart.FileHeader, folder string) (string, error) {
	if f.saveErr != nil {
		return "", f.saveErr
	}
	f.n++
	src, _ := header.Open()
	defer src.Close()
	data, _ := io.ReadAll(src)
	key := fmt.Sprintf("%s/%d.pdf", folder, f.n)
	f.objects[key] = data
	return "/uploads/" + key, nil
}

func (f *fakeDocStore) open(key string) (io.ReadCloser, int64, error) {
	data, ok := f.objects[key]
	if !ok {
		return nil, 0, errors.New("missing")
	}
	return io.NopCloser(bytes.NewReader(data)), int64(len(data)), nil
}

func (f *fakeDocStore) remove(key string) error {
	f.removed = append(f.removed, key)
	delete(f.objects, key)
	return nil
}

type docsEnv struct {
	db     *gorm.DB
	store  *fakeDocStore
	router *gin.Engine
}

func newDocsEnv(t *testing.T) *docsEnv {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&ProfileDocument{}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepository(db))
	e := &docsEnv{db: db, store: &fakeDocStore{objects: map[string][]byte{}}}
	svc.docs = e.store
	gin.SetMode(gin.TestMode)
	e.router = gin.New()
	h := NewHandler(svc)
	g := e.router.Group("/api/v1", func(c *gin.Context) {
		var id uint
		fmt.Sscan(c.GetHeader("X-User"), &id)
		c.Set("user_id", id)
		c.Next()
	})
	g.GET("/profile/documents", h.GetProfileDocuments)
	g.POST("/profile/documents", h.UploadProfileDocument)
	g.DELETE("/profile/documents/:id", h.DeleteProfileDocument)
	g.GET("/profile/documents/:id/file", h.GetProfileDocumentFile)
	return e
}

func (e *docsEnv) upload(user int, docType, name, contentType, body string) (int, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, name))
	h.Set("Content-Type", contentType)
	part, _ := w.CreatePart(h)
	part.Write([]byte(body))
	if docType != "" {
		w.WriteField("type", docType)
	}
	w.Close()
	req := httptest.NewRequest("POST", "/api/v1/profile/documents", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-User", fmt.Sprint(user))
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func (e *docsEnv) do(user int, method, path string) (int, *httptest.ResponseRecorder) {
	req := httptest.NewRequest(method, "/api/v1"+path, nil)
	req.Header.Set("X-User", fmt.Sprint(user))
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec
}

func (e *docsEnv) rows(user uint) []ProfileDocument {
	var docs []ProfileDocument
	e.db.Where("user_id = ?", user).Order("id").Find(&docs)
	return docs
}

func TestNewUploadsAreStoredPrivately(t *testing.T) {
	e := newDocsEnv(t)
	if code, body := e.upload(7, "id", "citizenship.pdf", "application/pdf", "%PDF-1"); code != 201 {
		t.Fatalf("upload: %d %s", code, body)
	}
	docs := e.rows(7)
	if len(docs) != 1 || docs[0].Type != "id" {
		t.Fatalf("rows: %+v", docs)
	}
	if !strings.HasPrefix(docs[0].URL, "/uploads/private/profile-documents/7/") {
		t.Fatalf("stored at %q, which the public /uploads route could serve", docs[0].URL)
	}
}

func TestUploadingToASlotReplacesTheOldFile(t *testing.T) {
	e := newDocsEnv(t)
	e.upload(7, "see", "old.pdf", "application/pdf", "old")
	first := e.rows(7)[0]
	if code, _ := e.upload(7, "see", "new.pdf", "application/pdf", "new"); code != 201 {
		t.Fatalf("replace: %d", code)
	}
	docs := e.rows(7)
	if len(docs) != 1 || docs[0].FileName != "new.pdf" {
		t.Fatalf("rows after replace: %+v", docs)
	}
	if len(e.store.removed) != 1 || "/uploads/"+e.store.removed[0] != first.URL {
		t.Fatalf("old object not removed: %v", e.store.removed)
	}
}

func TestFailedUploadKeepsTheOldFile(t *testing.T) {
	e := newDocsEnv(t)
	e.upload(7, "see", "old.pdf", "application/pdf", "old")
	e.store.saveErr = errors.New("storage down")
	if code, _ := e.upload(7, "see", "new.pdf", "application/pdf", "new"); code < 400 {
		t.Fatalf("status %d", code)
	}
	if docs := e.rows(7); len(docs) != 1 || docs[0].FileName != "old.pdf" || len(e.store.removed) != 0 {
		t.Fatalf("old file lost: %+v removed %v", docs, e.store.removed)
	}
}

func TestSlotsAreIndependentAndPerStudent(t *testing.T) {
	e := newDocsEnv(t)
	e.upload(7, "see", "a.pdf", "application/pdf", "a")
	e.upload(7, "hs", "b.pdf", "application/pdf", "b")
	e.upload(8, "see", "c.pdf", "application/pdf", "c")
	if len(e.rows(7)) != 2 || len(e.rows(8)) != 1 {
		t.Fatalf("student 7: %d rows, student 8: %d rows", len(e.rows(7)), len(e.rows(8)))
	}
}

func TestUnknownTypesBecomeOtherAndOthersAccumulate(t *testing.T) {
	e := newDocsEnv(t)
	for _, typ := range []string{"", "document", "image", "../../etc", "ID"} {
		if code, _ := e.upload(7, typ, "x.pdf", "application/pdf", "x"); code != 201 {
			t.Fatalf("type %q: %d", typ, code)
		}
	}
	for _, d := range e.rows(7) {
		if d.Type != "other" {
			t.Errorf("stored type %q", d.Type)
		}
	}
	if len(e.rows(7)) != 5 {
		t.Fatalf("%d rows, want 5", len(e.rows(7)))
	}
}

func TestOnlyPDFAndImagesAreAccepted(t *testing.T) {
	e := newDocsEnv(t)
	if code, _ := e.upload(7, "id", "page.html", "text/html", "<script>"); code != 400 {
		t.Fatalf("html: %d", code)
	}
}

func TestOwnerReadsTheFileInline(t *testing.T) {
	e := newDocsEnv(t)
	e.upload(7, "id", "citizenship.pdf", "application/pdf", "%PDF-secret")
	id := e.rows(7)[0].ID
	code, rec := e.do(7, "GET", fmt.Sprintf("/profile/documents/%d/file", id))
	if code != http.StatusOK || rec.Body.String() != "%PDF-secret" {
		t.Fatalf("%d %q", code, rec.Body.String())
	}
	h := rec.Header()
	if h.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") ||
		h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Cache-Control"), "private") ||
		!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("headers: %v", h)
	}
}

func TestSomeoneElsesFileIsNotFound(t *testing.T) {
	e := newDocsEnv(t)
	e.upload(7, "id", "citizenship.pdf", "application/pdf", "%PDF-secret")
	id := e.rows(7)[0].ID
	if code, rec := e.do(8, "GET", fmt.Sprintf("/profile/documents/%d/file", id)); code != 404 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("%d %q", code, rec.Body.String())
	}
	if code, _ := e.do(8, "DELETE", fmt.Sprintf("/profile/documents/%d", id)); code != 404 {
		t.Fatalf("delete by another student: %d", code)
	}
	if len(e.rows(7)) != 1 {
		t.Fatal("student 7's document was deleted")
	}
}

func TestLegacyPublicDocumentsCanStillBeViewed(t *testing.T) {
	e := newDocsEnv(t)
	e.store.objects["documents/123.pdf"] = []byte("legacy")
	e.db.Create(&ProfileDocument{UserID: 7, FileName: "old.pdf", Type: "document", MimeType: "application/pdf", URL: "/uploads/documents/123.pdf"})
	id := e.rows(7)[0].ID
	if code, rec := e.do(7, "GET", fmt.Sprintf("/profile/documents/%d/file", id)); code != 200 || rec.Body.String() != "legacy" {
		t.Fatalf("%d %q", code, rec.Body.String())
	}
}

func TestARowPointingOutsideUploadsIsNotServed(t *testing.T) {
	e := newDocsEnv(t)
	e.store.objects["secret.txt"] = []byte("nope")
	for _, url := range []string{"/uploads/../secret.txt", "https://evil.example/x.pdf", "/uploads/documents/../../secret.txt", ""} {
		e.db.Create(&ProfileDocument{UserID: 7, FileName: "x.pdf", URL: url})
	}
	for _, d := range e.rows(7) {
		if code, rec := e.do(7, "GET", fmt.Sprintf("/profile/documents/%d/file", d.ID)); code == 200 || strings.Contains(rec.Body.String(), "nope") {
			t.Errorf("url %q served: %d", d.URL, code)
		}
	}
}

func TestDeleteRemovesTheStoredObject(t *testing.T) {
	e := newDocsEnv(t)
	e.upload(7, "id", "citizenship.pdf", "application/pdf", "x")
	d := e.rows(7)[0]
	if code, _ := e.do(7, "DELETE", fmt.Sprintf("/profile/documents/%d", d.ID)); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if len(e.rows(7)) != 0 || len(e.store.removed) != 1 {
		t.Fatalf("rows %d, removed %v", len(e.rows(7)), e.store.removed)
	}
}

func TestDeleteKeepsAFileAnotherRowStillUses(t *testing.T) {
	e := newDocsEnv(t)
	e.db.Create(&ProfileDocument{UserID: 7, FileName: "a.pdf", URL: "/uploads/documents/1.pdf"})
	e.db.Create(&ProfileDocument{UserID: 8, FileName: "b.pdf", URL: "/uploads/documents/1.pdf"})
	d := e.rows(7)[0]
	e.do(7, "DELETE", fmt.Sprintf("/profile/documents/%d", d.ID))
	if len(e.store.removed) != 0 {
		t.Fatalf("removed a shared object: %v", e.store.removed)
	}
}
