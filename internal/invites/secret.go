package invites

import "strings"

// defaultJWTSecret is config's fallback for an unset JWT_SECRET. It is public,
// so anyone could sign opt-out tokens with it.
const defaultJWTSecret = "your-secret-key"

// ResolveSecret picks the secret for invite hashes and opt-out tokens:
// INVITE_SECRET if set, otherwise JWT_SECRET. ok is false when the result is
// empty or the built-in default, and the feature must then stay off.
func ResolveSecret(inviteSecret, jwtSecret string) (secret string, ok bool) {
	secret = inviteSecret
	if strings.TrimSpace(secret) == "" {
		secret = jwtSecret
	}
	if t := strings.TrimSpace(secret); t == "" || t == defaultJWTSecret {
		return "", false
	}
	return secret, true
}
