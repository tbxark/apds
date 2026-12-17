package access

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"
	"unicode/utf8"
)

// Project download passwords use PBKDF2 rather than the bcrypt used for the
// administrator (admin.go): they may be up to 128 characters, beyond bcrypt's
// 72-byte limit, and are stored by the server only. The administrator hash is
// an external format that lives in config and may come from other bcrypt tools.
const passwordIterations = 600_000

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
	return base64.RawStdEncoding.EncodeToString(salt) + "." + base64.RawStdEncoding.EncodeToString(digest), nil
}

func CheckPassword(hash, password string) bool {
	if !ValidPassword(password) {
		return false
	}
	rawSalt, rawDigest, ok := strings.Cut(hash, ".")
	if !ok {
		return false
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(rawSalt)
	digest, digestErr := base64.RawStdEncoding.DecodeString(rawDigest)
	if saltErr != nil || digestErr != nil || len(salt) != 16 || len(digest) != sha256.Size {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(digest, actual) == 1
}
