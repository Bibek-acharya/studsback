package forum

import (
	"testing"

	"github.com/gin-gonic/gin"
)

// Guards the route tree: /posts/trending (static) and /posts/:id (param) are
// siblings, which Gin only allows in recent versions.
func TestRegisterRoutesHandlesStaticAndParamSiblings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	mw := func(c *gin.Context) { c.Next() }

	RegisterRoutes(r, mw, mw, &Handler{})
}
