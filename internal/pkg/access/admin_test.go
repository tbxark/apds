package access

import (
	"strings"
	"testing"
)

func TestAdminPasswordHash(t *testing.T) {
	hash, err := HashAdminPassword("long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidAdminHash(hash); err != nil {
		t.Fatal(err)
	}
	if !CheckAdminPassword(hash, "long-enough-password") || CheckAdminPassword(hash, "another-password") {
		t.Fatal("hash must verify only its own password")
	}
	if CheckAdminPassword(hash, strings.Repeat("a", 100)) || CheckAdminPassword("", "long-enough-password") {
		t.Fatal("overlong input and an empty hash must never verify")
	}
	if _, err := HashAdminPassword("short"); err == nil {
		t.Fatal("short password was accepted")
	}
	if _, err := HashAdminPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("password over bcrypt's 72-byte limit was accepted")
	}
	if ValidAdminHash("plaintext") == nil {
		t.Fatal("plaintext accepted as a hash")
	}
}
