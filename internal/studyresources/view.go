// internal/studyresources/view.go
//
// The full-document viewer: GET /api/v1/study-resources/:id/view serves the
// WHOLE PDF inline, but only to a signed-in student who already holds it.
//
// It is the counterpart of /preview. /preview is public and never serves more
// than the sample; /view is behind authMW and never charges. A student who has
// not unlocked the file gets 403 and the frontend falls back to the sample, so
// opening the viewer can never spend coins — that stays the download route's job.
// Nothing here touches the download or view counters.
package studyresources

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"studsphere/backend/internal/shared/httpx"
	"studsphere/backend/internal/shared/response"
	"studsphere/backend/internal/shared/storage"

	"github.com/gin-gonic/gin"
)

// ViewGate is an optional capability of the DownloadGate: a read-only answer to
// "may this student read the whole file right now", with no charge and no
// allowance consumed. It is a separate interface so existing gates and test
// fakes keep compiling; a gate without it means /view refuses everyone.
type ViewGate interface {
	CanView(ctx context.Context, userID uint, resourceType string, resourceID uint64) (bool, error)
}

// ViewResource handles GET /api/v1/study-resources/:id/view.
func (h *Handler) ViewResource(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid resource ID")
		return
	}

	resource, err := h.service.GetPublishedResource(uint(id))
	if err != nil || !isPreviewablePDF(resource) {
		response.Error(c, http.StatusNotFound, "Resource not found")
		return
	}

	// A nil gate is an ungated deployment, the same convention as the download
	// route. A gate that cannot answer read-only fails closed.
	if h.gate != nil {
		vg, ok := h.gate.(ViewGate)
		if !ok {
			response.Error(c, http.StatusForbidden, "Unlock this resource to read it in full")
			return
		}
		userID, _ := httpx.CurrentUserID(c)
		allowed, err := vg.CanView(c.Request.Context(), userID, gateClassFor(resource), uint64(resource.ID))
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "Could not check access")
			return
		}
		if !allowed {
			response.Error(c, http.StatusForbidden, "Unlock this resource to read it in full")
			return
		}
	}

	objectKey := normalizeObjectKey(resource.FilePath)
	if objectKey == "" {
		response.Error(c, http.StatusNotFound, "File not found")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	reader, _, err := storage.GetWithContext(ctx, objectKey)
	if err != nil {
		response.Error(c, http.StatusNotFound, "File not found")
		return
	}
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}

	// private + no-store: this is the paid bytes, so no shared cache may keep them.
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", `inline; filename="document.pdf"`)
	c.DataFromReader(http.StatusOK, resource.FileSize, "application/pdf", reader, nil)
}
