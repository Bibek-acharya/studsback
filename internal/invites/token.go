package invites

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// Purpose labels keep the two uses of the secret from producing
// interchangeable MACs.
const (
	purposeEmailHash   = "studsphere/invites/email-hash/v1"
	purposeOptOutToken = "studsphere/invites/opt-out-token/v1"
)

// Tokens hashes invitee addresses and signs opt-out tokens with one secret.
type Tokens struct {
	secret []byte
}

func NewTokens(secret []byte) *Tokens {
	return &Tokens{secret: append([]byte(nil), secret...)}
}

func (t *Tokens) mac(purpose, message string) []byte {
	m := hmac.New(sha256.New, t.secret)
	m.Write([]byte(purpose))
	m.Write([]byte{0})
	m.Write([]byte(message))
	return m.Sum(nil)
}

// EmailHash is the keyed hash of an address already passed through
// NormalizeEmail.
func (t *Tokens) EmailHash(normalized string) string {
	return hex.EncodeToString(t.mac(purposeEmailHash, normalized))
}

// Sign returns a URL-safe opt-out token "<emailHash>.<expiry unix>.<mac>"
// valid for TokenTTL from now.
func (t *Tokens) Sign(emailHash string, now time.Time) string {
	body := emailHash + "." + strconv.FormatInt(now.Add(TokenTTL).Unix(), 10)
	return body + "." + t.signature(body)
}

func (t *Tokens) signature(body string) string {
	return base64.RawURLEncoding.EncodeToString(t.mac(purposeOptOutToken, body))
}

// Verify returns the email hash carried by a token that this secret signed
// and that has not expired.
func (t *Tokens) Verify(token string, now time.Time) (emailHash string, ok bool) {
	if len(t.secret) == 0 {
		return "", false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] == "" {
		return "", false
	}
	// Compared in encoded form, so only the one canonical spelling is accepted.
	if !hmac.Equal([]byte(parts[2]), []byte(t.signature(parts[0]+"."+parts[1]))) {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() > exp {
		return "", false
	}
	return parts[0], true
}
