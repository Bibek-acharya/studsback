package studyresources

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"studsphere/backend/internal/shared/response"
	"studsphere/backend/internal/shared/storage"

	"github.com/gin-gonic/gin"
)

// AdminViewFile is GET /api/v1/admin/study-resources/:id/file.
//
// A reviewer has to read what they are about to publish, and the public routes
// refuse anything unpublished. This serves the whole stored file for any status,
// behind the superadmin gate, and counts nothing. Only types a browser renders
// safely (PDF, images, video) go inline; everything else is an attachment, so an
// uploaded HTML or SVG file can never run in the admin's session.
func (h *Handler) AdminViewFile(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid resource ID")
		return
	}
	resource, err := h.service.GetResource(uint(id))
	if err != nil || resource == nil {
		response.Error(c, http.StatusNotFound, "Resource not found")
		return
	}
	objectKey := normalizeObjectKey(resource.FilePath)
	if objectKey == "" {
		response.Error(c, http.StatusNotFound, "File not found")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	reader, info, err := storage.GetWithContext(ctx, objectKey)
	if err != nil {
		response.Error(c, http.StatusNotFound, "File not found")
		return
	}
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}

	contentType := info.ContentType
	if contentType == "" {
		contentType = resource.MimeType
	}
	if IsVideoType(resource.ResourceType) {
		contentType = videoContentType(resource)
	}
	disposition := "attachment"
	lower := strings.ToLower(contentType)
	switch {
	case isPreviewablePDF(resource):
		contentType, disposition = "application/pdf", "inline"
	case strings.HasPrefix(lower, "video/"),
		strings.HasPrefix(lower, "image/") && !strings.Contains(lower, "svg"):
		disposition = "inline"
	case contentType == "":
		contentType = "application/octet-stream"
	}

	filename := resource.FileName
	if filename == "" {
		filename = resource.FilePath
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, sanitizeHeaderValue(filename)))
	c.DataFromReader(http.StatusOK, resource.FileSize, contentType, reader, nil)
}
