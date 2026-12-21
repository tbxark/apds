package access

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Project download passwords use PBKDF2 rather than the bcrypt used for the
// administrator (admin.go): they may be up to 128 characters, beyond bcrypt's
// 72-byte limit, and are stored by the server only. The administrator hash is
// an external format that lives in config and may come from other bcrypt tools.
//
// A hash is stored as pbkdf2-sha256$<iterations>$<salt>$<digest>, with
// unpadded standard base64, so the work factor can be raised later without
// breaking stored hashes. Hashes written before that format, <salt>.<digest>,
// used passwordIterations and are still accepted.
const (
	passwordIterations = 600_000
	// maxPasswordIterations bounds the work a stored hash can ask for.
	maxPasswordIterations = 10_000_000
	passwordScheme        = "pbkdf2-sha256"
)

func ValidPassword(password string) bool {
	n := utf8.RuneCountInString(password)
	return n >= 8 && n <= 128 && strings.TrimSpace(password) != ""
}

func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	digest, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, sha256.Size)
	if err != nil {
		return "", err
	}
	return passwordScheme + "$" + strconv.Itoa(passwordIterations) + "$" +
		base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(digest), nil
}

func CheckPassword(hash, password string) bool {
	if !ValidPassword(password) {
		return false
	}
	iterations, rawSalt, rawDigest, ok := parsePasswordHash(hash)
	if !ok {
		return false
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(rawSalt)
	digest, digestErr := base64.RawStdEncoding.DecodeString(rawDigest)
	if saltErr != nil || digestErr != nil || len(salt) != 16 || len(digest) != sha256.Size {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(digest, actual) == 1
}

// parsePasswordHash splits a stored hash in either format.
func parsePasswordHash(hash string) (iterations int, salt, digest string, ok bool) {
	if rest, found := strings.CutPrefix(hash, passwordScheme+"$"); found {
		parts := strings.Split(rest, "$")
		if len(parts) != 3 {
			return 0, "", "", false
		}
		iterations, err := strconv.Atoi(parts[0])
		if err != nil || iterations < 1 || iterations > maxPasswordIterations {
			return 0, "", "", false
		}
		return iterations, parts[1], parts[2], true
	}
	salt, digest, ok = strings.Cut(hash, ".")
	return passwordIterations, salt, digest, ok
}
