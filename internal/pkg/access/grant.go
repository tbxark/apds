package access

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Signer issues short-lived grants. Each grant is bound to a purpose, resource,
// and policy version. Replacing the signer invalidates outstanding grants.
type Signer [32]byte

func NewSigner() Signer {
	var signer Signer
	rand.Read(signer[:])
	return signer
}

// NewSignerFromSecret derives a deterministic 32-byte signing key from secret.
func NewSignerFromSecret(secret []byte) Signer {
	return Signer(sha256.Sum256(secret))
}

// NewSignerFromKey constructs a signer from a 32-byte key.
func NewSignerFromKey(key [32]byte) Signer {
	return Signer(key)
}

func (s *Signer) Issue(purpose, subject string, version int64, expires time.Time) string {
	deadline := strconv.FormatInt(expires.Unix(), 10)
	value := s.mac(purpose, subject, version, deadline)
	return deadline + "." + base64.RawURLEncoding.EncodeToString(value)
}

// Expiry returns a zero time for an expired, malformed, or mismatched grant.
func (s *Signer) Expiry(value, purpose, subject string, version int64, now time.Time) time.Time {
	deadline, rawMAC, ok := strings.Cut(value, ".")
	if !ok || len(rawMAC) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return time.Time{}
	}
	seconds, err := strconv.ParseInt(deadline, 10, 64)
	if err != nil {
		return time.Time{}
	}
	expires := time.Unix(seconds, 0)
	signature, err := base64.RawURLEncoding.DecodeString(rawMAC)
	if err != nil || !now.Before(expires) || !hmac.Equal(signature, s.mac(purpose, subject, version, deadline)) {
		return time.Time{}
	}
	return expires
}

func (s *Signer) mac(purpose, subject string, version int64, deadline string) []byte {
	mac := hmac.New(sha256.New, s[:])
	_, _ = fmt.Fprintf(mac, "%s/%s/%d/%s", purpose, subject, version, deadline)
	return mac.Sum(nil)
}
