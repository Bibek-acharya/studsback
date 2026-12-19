package auth

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"studsphere/backend/internal/shared/response"
	"studsphere/backend/internal/shared/storage"
	"studsphere/backend/internal/shared/utils"
)

// The document types a student's profile asks for, one file each. Uploading
// to one replaces the previous file. Anything else is kept as "other" and
// accumulates.
var profileDocumentSlots = map[string]bool{"id": true, "see": true, "hs": true, "char": true, "photo": true}

const profileDocumentOther = "other"

func normalizeProfileDocumentType(t string) string {
	if profileDocumentSlots[t] {
		return t
	}
	return profileDocumentOther
}

// profileDocStore is where document bytes live.
type profileDocStore interface {
	save(header *multipart.FileHeader, folder string) (string, error)
	open(key string) (io.ReadCloser, int64, error)
	remove(key string) error
}

type objectDocStore struct{}

func (objectDocStore) save(header *multipart.FileHeader, folder string) (string, error) {
	url, err := utils.SaveUploadedDocument(header, folder)
	if err != nil {
		url, err = utils.SaveUploadedImage(header, folder)
	}
	return url, err
}

func (objectDocStore) open(key string) (io.ReadCloser, int64, error) {
	r, info, err := storage.Get(key)
	if err != nil {
		return nil, 0, err
	}
	rc, ok := r.(io.ReadCloser)
	if !ok {
		rc = io.NopCloser(r)
	}
	return rc, info.Size, nil
}

func (objectDocStore) remove(key string) error { return storage.DeleteObject(key) }

var errProfileDocumentNotFound = errors.New("document not found")

// profileDocumentKey turns a stored URL into an object key, or "" when the URL
// is not a plain path under /uploads. The URL is server-written, but this is
// what stops a bad row from reading or deleting some other object.
func profileDocumentKey(url string) string {
	key, ok := strings.CutPrefix(url, "/uploads/")
	if !ok || key == "" || strings.ContainsAny(key, "\\%?#") || path.Clean(key) != key || strings.HasPrefix(key, "/") {
		return ""
	}
	return key
}

// profileDocumentContentType is derived from the stored name, not from what
// the browser claimed, and only for the types uploads allow.
func profileDocumentContentType(key string) string {
	switch strings.ToLower(path.Ext(key)) {
	case ".pdf":
		return "application/pdf"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	}
	return "application/octet-stream"
}

func (s *Service) UploadProfileDocument(userID uint, file *multipart.FileHeader, docType string) (*ProfileDocument, error) {
	docType = normalizeProfileDocumentType(docType)
	url, err := s.docs.save(file, fmt.Sprintf("private/profile-documents/%d", userID))
	if err != nil {
		return nil, errors.New("Failed to upload file: " + err.Error())
	}
	doc := &ProfileDocument{UserID: userID, FileName: file.Filename, FileSize: file.Size, Type: docType, MimeType: file.Header.Get("Content-Type"), URL: url}

	var replaced []ProfileDocument
	err = s.repo.db.Transaction(func(tx *gorm.DB) error {
		if docType != profileDocumentOther {
			if err := tx.Where("user_id = ? AND type = ?", userID, docType).Find(&replaced).Error; err != nil {
				return err
			}
			if len(replaced) > 0 {
				if err := tx.Where("user_id = ? AND type = ?", userID, docType).Delete(&ProfileDocument{}).Error; err != nil {
					return err
				}
			}
		}
		return tx.Create(doc).Error
	})
	if err != nil {
		if key := profileDocumentKey(url); key != "" {
			_ = s.docs.remove(key)
		}
		return nil, errors.New("Failed to save document record")
	}
	for _, old := range replaced {
		s.removeProfileDocumentObject(old.URL)
	}
	return doc, nil
}

func (s *Service) DeleteProfileDocument(docID, userID uint) error {
	doc, err := s.repo.FindProfileDocumentByID(docID, userID)
	if err != nil {
		return errProfileDocumentNotFound
	}
	if err := s.repo.DeleteProfileDocument(doc.ID, userID); err != nil {
		return err
	}
	s.removeProfileDocumentObject(doc.URL)
	return nil
}

// removeProfileDocumentObject deletes the stored file once no row refers to it.
func (s *Service) removeProfileDocumentObject(url string) {
	key := profileDocumentKey(url)
	if key == "" {
		return
	}
	var n int64
	if err := s.repo.db.Model(&ProfileDocument{}).Where("url = ?", url).Count(&n).Error; err != nil || n > 0 {
		return
	}
	if err := s.docs.remove(key); err != nil {
		log.Printf("auth: could not remove profile document object: %v", err)
	}
}

func (s *Service) OpenProfileDocument(docID, userID uint) (*ProfileDocument, io.ReadCloser, int64, error) {
	doc, err := s.repo.FindProfileDocumentByID(docID, userID)
	if err != nil {
		return nil, nil, 0, errProfileDocumentNotFound
	}
	key := profileDocumentKey(doc.URL)
	if key == "" {
		return nil, nil, 0, errProfileDocumentNotFound
	}
	rc, size, err := s.docs.open(key)
	if err != nil {
		return nil, nil, 0, errProfileDocumentNotFound
	}
	return doc, rc, size, nil
}

// GetProfileDocumentFile streams the caller's own document. The files are not
// reachable through the public /uploads route, so this is the only way to read
// one, and only its owner can.
func (h *Handler) GetProfileDocumentFile(c *gin.Context) {
	id, err := parseUintParam(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusNotFound, "Document not found")
		return
	}
	userID, _ := c.Get("user_id")
	uid, _ := userID.(uint)
	doc, rc, size, err := h.service.OpenProfileDocument(id, uid)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Document not found")
		return
	}
	defer rc.Close()

	key := profileDocumentKey(doc.URL)
	contentType := profileDocumentContentType(key)
	disposition := "inline"
	if contentType == "application/octet-stream" {
		disposition = "attachment"
	}
	name := strings.NewReplacer(`"`, "", "\r", "", "\n", "", "\\", "").Replace(doc.FileName)
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, name))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'")
	c.DataFromReader(http.StatusOK, size, contentType, rc, nil)
}

func parseUintParam(s string) (uint, error) {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n == 0 {
		return 0, errors.New("invalid id")
	}
	return uint(n), nil
}
