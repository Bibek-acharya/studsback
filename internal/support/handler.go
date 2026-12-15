package support

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"studsphere/backend/internal/shared/response"
	"studsphere/backend/internal/shared/storage"
)

const (
	maxAttachmentBytes = 5 << 20
	maxRequestBytes    = 6 << 20
)

var attachmentTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".pdf":  "application/pdf",
}

var unsafeNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// fileStore abstracts attachment storage so tests can use a fake.
type fileStore interface {
	Put(key string, data []byte, contentType string) error
	Open(key string) (io.ReadCloser, error)
	Delete(key string) error
}

type minioStore struct{}

func (minioStore) Put(key string, data []byte, contentType string) error {
	return storage.UploadBytes(key, data, contentType)
}

// Open returns the object reader. storage.Get hands back a *minio.Object typed
// as io.Reader; it must be closed or its goroutine and connection leak.
func (minioStore) Open(key string) (io.ReadCloser, error) {
	r, _, err := storage.Get(key)
	if err != nil {
		return nil, err
	}
	if rc, ok := r.(io.ReadCloser); ok {
		return rc, nil
	}
	return io.NopCloser(r), nil
}

func (minioStore) Delete(key string) error { return storage.DeleteObject(key) }

type Handler struct {
	service *Service
	store   fileStore
}

func NewHandler(svc *Service) *Handler {
	return &Handler{service: svc, store: minioStore{}}
}

func getUserID(c *gin.Context) uint {
	id, ok := c.Get("user_id")
	if !ok {
		return 0
	}
	u, _ := id.(uint)
	return u
}

func parseID(c *gin.Context, name string) (uint, bool) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || id == 0 {
		response.Error(c, http.StatusBadRequest, "Invalid "+name)
		return 0, false
	}
	return uint(id), true
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		response.Error(c, http.StatusNotFound, "Ticket not found")
	case errors.Is(err, ErrInvalidTopic), errors.Is(err, ErrValidation):
		response.Error(c, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrResolved):
		response.Error(c, http.StatusConflict, "Ticket is resolved")
	case errors.Is(err, ErrRateLimited):
		response.Error(c, http.StatusTooManyRequests, "Too many tickets, try again later")
	default:
		log.Printf("support: %v", err)
		response.Error(c, http.StatusInternalServerError, "Internal error")
	}
}

const tooLargeMsg = "Attachment is too large (max 5 MB)"

// isTooLarge reports whether a form-parse error came from the MaxBytesReader cap.
func isTooLarge(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe)
}

func authedUser(c *gin.Context) (uint, bool) {
	uid := getUserID(c)
	if uid == 0 {
		response.Error(c, http.StatusUnauthorized, "Authentication required")
		return 0, false
	}
	return uid, true
}

func (h *Handler) CreateTicket(c *gin.Context) {
	uid, ok := authedUser(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBytes)

	in := CreateInput{
		Topic:   c.PostForm("topic"),
		Subject: c.PostForm("subject"),
		Message: c.PostForm("message"),
	}

	var data []byte
	var ctype, name string
	fh, err := c.FormFile("attachment")
	switch {
	case err == nil:
		name = filepath.Base(fh.Filename)
		ext := strings.ToLower(filepath.Ext(name))
		ctype = attachmentTypes[ext]
		if ctype == "" {
			response.Error(c, http.StatusBadRequest, "Attachment must be png, jpg, jpeg or pdf")
			return
		}
		if fh.Size > maxAttachmentBytes {
			response.Error(c, http.StatusRequestEntityTooLarge, tooLargeMsg)
			return
		}
		f, err := fh.Open()
		if err != nil {
			response.Error(c, http.StatusBadRequest, "Cannot read attachment")
			return
		}
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(f, maxAttachmentBytes+1))
		if err != nil || len(data) > maxAttachmentBytes {
			response.Error(c, http.StatusRequestEntityTooLarge, tooLargeMsg)
			return
		}
	case errors.Is(err, http.ErrMissingFile):
	case isTooLarge(err):
		response.Error(c, http.StatusRequestEntityTooLarge, tooLargeMsg)
		return
	default:
		response.Error(c, http.StatusBadRequest, "Invalid or oversized request")
		return
	}

	var key string
	if data != nil {
		safe := unsafeNameChars.ReplaceAllString(name, "_")
		key = fmt.Sprintf("support/%d/%s-%s", uid, uuid.NewString(), safe)
		if err := h.store.Put(key, data, ctype); err != nil {
			log.Printf("support: upload attachment: %v", err)
			response.Error(c, http.StatusInternalServerError, "Failed to store attachment")
			return
		}
		in.Attachment = &Attachment{Key: key, Name: name}
	}

	d, err := h.service.Create(c.Request.Context(), uid, in)
	if err != nil {
		if key != "" {
			if derr := h.store.Delete(key); derr != nil {
				log.Printf("support: cleanup %s: %v", key, derr)
			}
		}
		fail(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Ticket created", d)
}

func (h *Handler) ListTickets(c *gin.Context) {
	uid, ok := authedUser(c)
	if !ok {
		return
	}
	out, err := h.service.List(uid, c.Query("status"))
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Tickets fetched", out)
}

func (h *Handler) GetTicket(c *gin.Context) {
	uid, ok := authedUser(c)
	if !ok {
		return
	}
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	d, err := h.service.Get(uid, id)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Ticket fetched", d)
}

type replyRequest struct {
	Body string `json:"body"`
}

func (h *Handler) Reply(c *gin.Context) {
	uid, ok := authedUser(c)
	if !ok {
		return
	}
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req replyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request body")
		return
	}
	m, err := h.service.Reply(c.Request.Context(), uid, id, req.Body)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Reply sent", gin.H{"id": m.ID})
}

func (h *Handler) DownloadAttachment(c *gin.Context) {
	uid, ok := authedUser(c)
	if !ok {
		return
	}
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	mid, ok := parseID(c, "messageId")
	if !ok {
		return
	}
	key, name, err := h.service.AttachmentFor(uid, id, mid)
	if err != nil {
		fail(c, err)
		return
	}
	h.serveAttachment(c, key, name)
}

func (h *Handler) serveAttachment(c *gin.Context, key, name string) {
	r, err := h.store.Open(key)
	if err != nil {
		log.Printf("support: open attachment %s: %v", key, err)
		response.Error(c, http.StatusInternalServerError, "Failed to read attachment")
		return
	}
	defer r.Close()
	ctype := attachmentTypes[strings.ToLower(filepath.Ext(key))]
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", unsafeNameChars.ReplaceAllString(name, "_")))
	c.DataFromReader(http.StatusOK, -1, ctype, r, nil)
}

// AdminGetTicket returns any ticket's full thread and owner for staff.
func (h *Handler) AdminGetTicket(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	d, err := h.service.GetAny(id)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Ticket fetched", d)
}

// AdminDownloadAttachment serves any ticket's attachment to staff.
func (h *Handler) AdminDownloadAttachment(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	mid, ok := parseID(c, "messageId")
	if !ok {
		return
	}
	key, name, err := h.service.AttachmentForAny(id, mid)
	if err != nil {
		fail(c, err)
		return
	}
	h.serveAttachment(c, key, name)
}

func (h *Handler) AdminList(c *gin.Context) {
	out, err := h.service.ListAll(c.Query("status"))
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Tickets fetched", out)
}

func (h *Handler) AdminReply(c *gin.Context) {
	uid, ok := authedUser(c)
	if !ok {
		return
	}
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req replyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request body")
		return
	}
	m, err := h.service.StaffReply(c.Request.Context(), uid, id, req.Body)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Reply sent", gin.H{"id": m.ID})
}

type statusRequest struct {
	Status string `json:"status"`
}

func (h *Handler) AdminSetStatus(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req statusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request body")
		return
	}
	if err := h.service.SetStatus(c.Request.Context(), id, req.Status); err != nil {
		fail(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Status updated", nil)
}
