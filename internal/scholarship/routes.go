package scholarship

import (
	"net/http"
	"studsphere/backend/internal/shared/middleware"

	"studsphere/backend/internal/shared/response"

	"github.com/gin-gonic/gin"
)

func RegisterRoutes(r *gin.Engine, authMW gin.HandlerFunc, h *Handler) {
	if h == nil {
		return
	}

	v1 := r.Group("/api/v1")
	{
		education := v1.Group("/education")
		{
			education.GET("/scholarships", h.GetScholarships)
			education.GET("/scholarships/:id", h.GetScholarshipByID)
			education.GET("/scholarships/:id/similar", h.GetSimilarScholarships)
			education.GET("/scholarships/:id/exam-centers", h.GetAvailableExamCenters)
			education.POST("/scholarships/:id/apply", h.ApplyScholarship)
			education.POST("/scholarships/recommend", middleware.OptionalAuth(), h.RecommendScholarships)
		}

		public := v1.Group("")
		{
			public.POST("/scholarships/upload", h.UploadFile)
			public.POST("/scholarships/:id/pay", h.ProcessPayment)
			public.POST("/scholarships/pay/:id/confirm", h.ConfirmPayment)
			public.POST("/scholarships/pay/:id/receipt", h.uploadBankReceipt)
			public.POST("/scholarships/pay/esewa/initiate", h.InitiateEsewaPayment)
			public.POST("/scholarships/pay/esewa/verify", h.VerifyEsewaPayment)
		}

		protected := v1.Group("")
		protected.Use(authMW)
		{
			protected.GET("/scholarships/my-applications", requireApplicantAccount, h.GetMyApplications)
			protected.GET("/scholarships/applications/:id", requireApplicantAccount, h.GetApplication)
			protected.PUT("/scholarships/applications/:id", requireApplicantAccount, h.UpdateApplication)
			protected.DELETE("/scholarships/applications/:id", requireApplicantAccount, h.DeleteApplication)
			protected.GET("/profile/recommendation-context", h.GetRecommendationContext)
		}

		provider := v1.Group("/providers")
		provider.Use(authMW)
		{
			provider.POST("/payments/:id/approve", h.ApprovePayment)
		}

		// Platform admin ONLY, from this module's own role list rather than the
		// shared roleMW. See access.go: ScholarshipApplication carries a guardian's
		// name and phone, both parents' occupations, the household's monthly income
		// and family size, the permanent and temporary address to ward and tole, and
		// a documents blob — and ApplicationFindAll has no provider predicate, so a
		// provider account reaching it through roleMW saw EVERY applicant's, not its
		// own.
		//
		// No provider capability is lost: a provider reviewing applications to its own
		// scholarships goes through internal/scholarshipprovider, whose queries all
		// filter on provider_id.
		admin := v1.Group("/admin")
		admin.Use(authMW)
		admin.Use(RequirePlatformAdmin())
		{
			admin.GET("/scholarships", h.GetAllApplications)
			admin.GET("/scholarships/list", h.AdminListScholarships)
			admin.GET("/scholarships/:id", h.GetScholarshipByID)
			admin.POST("/scholarships", h.AdminCreateScholarship)
			admin.PUT("/scholarships/:id", h.AdminUpdateScholarship)
			admin.DELETE("/scholarships/:id", h.AdminDeleteScholarship)

			admin.GET("/scholarship-applications", h.GetAllApplications)
			admin.GET("/scholarship-applications/:id", h.GetApplication)
			admin.PUT("/scholarship-applications/:id/status", h.UpdateApplicationStatus)
			admin.GET("/scholarship-applications/scholarship/:scholarshipId", h.GetApplicationsByScholarship)
			admin.POST("/payments/verify-esewa", h.VerifyPendingEsewaPayments)
			admin.POST("/payments/send-admit-cards", h.SendAdmitCards)
		}
	}
}

// RequirePlatformAdmin is the operator gate for /admin.
//
// Refused before the handler and before the body is parsed, so it is a role
// question answered with no lookup and nothing to disclose. It reads the same
// PlatformAdminRoles() as the module's IsPlatformAdmin, so the middleware at the
// edge and any service-level check cannot drift apart.
func RequirePlatformAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		role, _ := c.Get("user_role")
		roleStr, _ := role.(string)
		if !IsPlatformAdmin(roleStr) {
			response.Error(c, http.StatusForbidden, "This route is restricted to platform administrators")
			c.Abort()
			return
		}
		c.Next()
	}
}
