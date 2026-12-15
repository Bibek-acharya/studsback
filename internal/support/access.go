package support

// PlatformAdminRoles are the roles allowed to use the staff support routes
// (list all tickets, reply as staff, change status). It must stay aligned with
// system.PlatformAdminRoles(); cmd/server/main.go builds the route gate from it
// instead of the wide multi-tenant roleMW, which admits scholarship_provider,
// institution and sub-user accounts.
func PlatformAdminRoles() []string {
	return []string{"admin", "super_admin", "superadmin"}
}
