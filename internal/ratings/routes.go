package ratings

import "github.com/gin-gonic/gin"

// RegisterRoutes mounts the review routes for study resources and mock tests.
//
// Reading is public but behind optionalAuthMW so the viewer's own review can be
// marked; writing needs a session. Both targets share the `:id` wildcard name
// their modules already use, which gin requires on a shared prefix.
func RegisterRoutes(r *gin.Engine, authMW, optionalAuthMW gin.HandlerFunc, h *Handler) {
	if h == nil {
		return
	}
	v1 := r.Group("/api/v1")
	for prefix, target := range map[string]string{
		"/study-resources": TargetResource,
		"/mock-tests":      TargetMockTest,
	} {
		v1.GET(prefix+"/:id/reviews", optionalAuthMW, h.List(target))
		v1.PUT(prefix+"/:id/reviews", authMW, h.Submit(target))
		v1.DELETE(prefix+"/:id/reviews", authMW, h.Delete(target))
	}
}
