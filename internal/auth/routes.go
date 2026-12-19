package auth

import (
	"time"

	"studsphere/backend/internal/shared/middleware"
	"studsphere/backend/internal/shared/response"

	"github.com/gin-gonic/gin"
)

func RegisterRoutes(r *gin.Engine, authMW, roleMW gin.HandlerFunc, h *Handler) {
	if h == nil {
		return
	}

	// Pre-flight abuse limits (docs/coin-system/04-implementation-plan.md §2.2).
	// IP alone is a weak key: campus networks in India and Nepal put thousands
	// of students behind one NAT, so the per-email rule on /send-otp is what
	// actually caps OTP abuse without punishing a shared network.
	registerLimit := middleware.RateLimit(middleware.NewLimiter(5, time.Hour), middleware.ClientIPKey)
	sendOTPLimit := middleware.RateLimitAll(
		middleware.Limit{Limiter: middleware.NewLimiter(5, time.Hour), Key: middleware.ClientIPKey},
		middleware.Limit{Limiter: middleware.NewLimiter(3, time.Hour), Key: middleware.JSONFieldKey("email")},
	)
	verifyOTPLimit := middleware.RateLimit(middleware.NewLimiter(10, time.Hour), middleware.ClientIPKey)

	v1 := r.Group("/api/v1")
	{
		auth := v1.Group("/auth")
		{
			auth.POST("/register", registerLimit, h.Register)
			auth.POST("/login", h.Login)
			auth.POST("/logout", h.Logout)
			auth.POST("/send-otp", sendOTPLimit, h.SendOTP)
			auth.POST("/verify-otp", verifyOTPLimit, h.VerifyOTP)
			auth.POST("/reset-password", h.ResetPassword)
			auth.POST("/totp/verify", h.VerifyLoginTOTP)
			auth.GET("/google", h.GoogleLogin)
			auth.GET("/google/callback", h.GoogleCallback)
		}

		institutionAuth := v1.Group("/institutions/auth")
		{
			institutionAuth.POST("/register", h.InstitutionRegister)
			institutionAuth.POST("/claim", h.ClaimRegister)
			institutionAuth.POST("/login", h.InstitutionLogin)
			institutionAuth.POST("/send-otp", sendOTPLimit, h.SendOTP)
			institutionAuth.POST("/reset-password", h.ResetPassword)
			institutionAuth.GET("/google", h.InstitutionGoogleLogin)
			institutionAuth.GET("/google/callback", h.InstitutionGoogleCallback)
		}

		scholarshipProviderAuth := v1.Group("/scholarship-providers/auth")
		{
			scholarshipProviderAuth.POST("/register", h.ScholarshipProviderRegister)
			scholarshipProviderAuth.POST("/login", h.ScholarshipProviderLogin)
			scholarshipProviderAuth.POST("/send-otp", sendOTPLimit, h.SendOTP)
			scholarshipProviderAuth.POST("/reset-password", h.ResetPassword)
			scholarshipProviderAuth.GET("/google", h.ScholarshipProviderGoogleLogin)
			scholarshipProviderAuth.GET("/google/callback", h.ScholarshipProviderGoogleCallback)
		}

		superadminAuth := v1.Group("/superadmin/auth")
		{
			superadminAuth.POST("/register", h.SuperadminRegister)
			superadminAuth.POST("/login", h.SuperadminLogin)
		}

		superadmin := v1.Group("/superadmin")
		superadmin.Use(authMW, superadminOnly())
		{
			superadmin.GET("/dashboard/stats", h.GetDashboardStats)
			superadmin.GET("/dashboard/overview", h.GetDashboardOverview)
			superadmin.GET("/users", h.ListAllUsers)
			superadmin.GET("/users/:id/education", h.GetUserEducation)
			superadmin.GET("/users/:id", h.GetUserDetail)
			superadmin.PUT("/users/:id/suspend", h.SuspendUser)
			superadmin.PUT("/users/:id/reinstate", h.ReinstateUser)
			superadmin.GET("/pending-providers", h.ListPendingScholarshipProviders)
			superadmin.GET("/providers", h.ListVerifiedScholarshipProviders)
			superadmin.POST("/providers/approve", h.ApproveScholarshipProvider)
			superadmin.GET("/pending-institutions", h.ListPendingInstitutions)
			superadmin.GET("/institutions", h.ListVerifiedInstitutions)
			superadmin.GET("/institutions/search", h.SearchAllInstitutions)
			superadmin.GET("/rejected-institutions", h.ListRejectedInstitutions)
			superadmin.POST("/institutions", h.CreateInstitution)
			superadmin.GET("/institutions/:id", h.GetInstitution)
			superadmin.POST("/institutions/approve", h.ApproveInstitution)
			superadmin.POST("/institutions/claim-approve", h.ApproveClaimRequest)
			superadmin.POST("/institutions/claim-reject", h.RejectClaimRequest)
			superadmin.PUT("/institutions/:id", h.UpdateInstitution)
			superadmin.PUT("/institutions/:id/access", h.UpdateInstitutionProfileAccess)
			superadmin.PUT("/institutions/:id/payment", h.RecordInstitutionPayment)
			superadmin.PUT("/institutions/:id/verify", h.VerifyInstitution)
			superadmin.PUT("/institutions/:id/feature", h.ToggleInstitutionFeatured)
			superadmin.PUT("/institutions/:id/suspend", h.SuspendInstitution)
			superadmin.DELETE("/institutions/:id", h.DeleteInstitution)
			superadmin.POST("/upload", h.SuperadminUploadFile)

			superadmin.GET("/programs", h.ListAllPrograms)
			superadmin.GET("/programs/:id", h.GetProgramForInstitution)
			superadmin.POST("/programs", h.CreateProgramForInstitution)
			superadmin.PUT("/programs/:id", h.UpdateProgramForInstitution)
			superadmin.DELETE("/programs/:id", h.DeleteProgramForInstitution)

			superadmin.GET("/entrances", h.ListAllEntrances)
			superadmin.GET("/entrances/:id", h.GetEntranceForInstitution)
			superadmin.POST("/entrances", h.CreateEntranceForInstitution)
			superadmin.PUT("/entrances/:id", h.UpdateEntranceForInstitution)
			superadmin.DELETE("/entrances/:id", h.DeleteEntranceForInstitution)
			superadmin.GET("/entrances/:id/applicants", h.GetEntranceApplicantsForInstitution)

			superadmin.GET("/admission-pages", h.ListAllAdmissionPages)
			superadmin.POST("/admission-pages", h.CreateAdmissionPageForInstitution)
			superadmin.PUT("/admission-pages/:id", h.UpdateAdmissionPageForInstitution)
			superadmin.DELETE("/admission-pages/:id", h.DeleteAdmissionPageForInstitution)
		}

		institutionProtected := v1.Group("/institutions")
		institutionProtected.Use(authMW)
		{
			institutionProtected.GET("/profile-access", h.GetMyProfileAccess)
			institutionProtected.GET("/preferences", h.GetInstitutionPreferences)
			institutionProtected.POST("/preferences", h.SaveInstitutionPreferences)
		}

		protected := v1.Group("")
		protected.Use(authMW)
		{
			protected.GET("/profile", h.GetProfile)
			protected.PUT("/profile", h.UpdateProfile)
			protected.PUT("/auth/change-password", h.ChangePassword)
			protected.GET("/profile/education", h.GetEducationEntries)
			protected.POST("/profile/education", h.CreateEducationEntry)
			protected.PUT("/profile/education/:id", h.UpdateEducationEntry)
			protected.DELETE("/profile/education/:id", h.DeleteEducationEntry)
			protected.GET("/profile/documents", h.GetProfileDocuments)
			protected.POST("/profile/documents", h.UploadProfileDocument)
			protected.GET("/profile/documents/:id/file", h.GetProfileDocumentFile)
			protected.DELETE("/profile/documents/:id", h.DeleteProfileDocument)
			protected.POST("/preferences", h.SavePreferences)
			protected.POST("/auth/profile/picture", h.UploadProfilePicture)
			protected.GET("/auth/sessions", h.GetSessions)
			protected.DELETE("/auth/sessions/:id", h.RevokeSession)
			protected.DELETE("/auth/sessions", h.RevokeAllSessions)
			protected.POST("/auth/totp/generate", h.GenerateTOTP)
			protected.POST("/auth/totp/enable", h.EnableTOTP)
			protected.POST("/auth/totp/disable", h.DisableTOTP)
			protected.POST("/auth/deactivate", h.DeactivateAccount)
			protected.POST("/auth/delete-queue", h.QueueDeletion)
			protected.POST("/auth/cancel-deletion", h.CancelDeletion)
			protected.GET("/auth/deletion-status", h.GetDeletionStatus)
		}
	}
}

func superadminOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		role, exists := c.Get("user_role")
		if !exists || (role.(string) != "superadmin" && role.(string) != "super_admin") {
			response.Error(c, 403, "Superadmin access required")
			c.Abort()
			return
		}
		c.Next()
	}
}
