package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Token prefixes make each kind of secret visually distinct from the others
// (and from e.g. inventory system credentials) in logs and admin tooling.
const (
	SessionTokenPrefix = "vs_" // vendor portal session token
)

// GenerateToken returns prefix followed by 32 random bytes, hex-encoded. The
// plaintext is handed to the caller exactly once - only its hash (HashAPIKey)
// is ever persisted.
func GenerateToken(prefix string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return prefix + hex.EncodeToString(buf), nil
}

// HashAPIKey returns the SHA-256 digest of a plaintext API key, used both to
// store it and to look it up on incoming requests. Unlike a password, a
// high-entropy 32-byte token doesn't need a slow/salted hash - a fast digest
// plus an indexed exact-match lookup is the standard approach for API
// tokens (this is what GitHub PATs and Stripe keys do).
func HashAPIKey(plaintext string) []byte {
	sum := sha256.Sum256([]byte(plaintext))
	return sum[:]
}
