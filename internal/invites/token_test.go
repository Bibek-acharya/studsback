package invites

import (
	"testing"
	"time"
)

var tokenNow = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func TestTokenRoundTrip(t *testing.T) {
	tk := NewTokens([]byte("secret-one"))
	hash := tk.EmailHash("a@x.com")
	got, ok := tk.Verify(tk.Sign(hash, tokenNow), tokenNow.Add(364*24*time.Hour))
	if !ok || got != hash {
		t.Fatalf("Verify = %q, %v; want %q, true", got, ok, hash)
	}
}

func TestTokenFlippedCharacterFails(t *testing.T) {
	tk := NewTokens([]byte("secret-one"))
	token := tk.Sign(tk.EmailHash("a@x.com"), tokenNow)
	for i := range token {
		b := []byte(token)
		b[i] ^= 1
		if _, ok := tk.Verify(string(b), tokenNow); ok {
			t.Fatalf("token with character %d flipped verified", i)
		}
	}
}

func TestTokenOtherSecretFails(t *testing.T) {
	tk := NewTokens([]byte("secret-one"))
	token := tk.Sign(tk.EmailHash("a@x.com"), tokenNow)
	if _, ok := NewTokens([]byte("secret-two")).Verify(token, tokenNow); ok {
		t.Fatal("token verified under another secret")
	}
}

func TestTokenExpires(t *testing.T) {
	tk := NewTokens([]byte("secret-one"))
	token := tk.Sign(tk.EmailHash("a@x.com"), tokenNow)
	if _, ok := tk.Verify(token, tokenNow.Add(366*24*time.Hour)); ok {
		t.Fatal("expired token verified")
	}
}

func TestTokenMalformed(t *testing.T) {
	tk := NewTokens([]byte("secret-one"))
	for _, token := range []string{"", "a.b", "a.b.c", "..", "a.b.c.d"} {
		if _, ok := tk.Verify(token, tokenNow); ok {
			t.Fatalf("Verify(%q) ok", token)
		}
	}
}

func TestTokenEmptySecretFailsClosed(t *testing.T) {
	tk := NewTokens(nil)
	if _, ok := tk.Verify(tk.Sign(tk.EmailHash("a@x.com"), tokenNow), tokenNow); ok {
		t.Fatal("token verified with an empty secret")
	}
}

func TestEmailHash(t *testing.T) {
	a := NewTokens([]byte("secret-one"))
	if a.EmailHash("a@x.com") != NewTokens([]byte("secret-one")).EmailHash("a@x.com") {
		t.Fatal("hash not stable")
	}
	if a.EmailHash("a@x.com") == NewTokens([]byte("secret-two")).EmailHash("a@x.com") {
		t.Fatal("hash does not depend on secret")
	}
	if a.EmailHash("a@x.com") == a.EmailHash("b@x.com") {
		t.Fatal("hash does not depend on address")
	}
}
