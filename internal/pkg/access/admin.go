package access

import (
	"crypto/rand"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	adminBcryptCost   = 12
	minAdminPassword  = 8
	maxBcryptPassword = 72 // bcrypt ignores input past 72 bytes
)

// HashAdminPassword returns the bcrypt hash stored in distribution.admin.password_hash.
func HashAdminPassword(password string) (string, error) {
	if len(password) < minAdminPassword {
		return "", fmt.Errorf("password must be at least %d characters", minAdminPassword)
	}
	if len(password) > maxBcryptPassword {
		return "", fmt.Errorf("password must be at most %d bytes", maxBcryptPassword)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), adminBcryptCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// CheckAdminPassword reports whether password matches a bcrypt hash.
func CheckAdminPassword(hash, password string) bool {
	if len(password) > maxBcryptPassword {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// ValidAdminHash reports whether hash is a well-formed bcrypt hash.
func ValidAdminHash(hash string) error {
	if _, err := bcrypt.Cost([]byte(hash)); err != nil {
		return errors.New("not a bcrypt hash; create one with `apds hash-password`")
	}
	return nil
}

// GeneratePassword returns a random password with 130 bits of entropy.
func GeneratePassword() string {
	return rand.Text()
}
