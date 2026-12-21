package access

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestHashPasswordWritesSelfDescribingHash(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$600000$") || strings.Count(hash, "$") != 3 {
		t.Fatalf("HashPassword = %q, want pbkdf2-sha256$600000$<salt>$<digest>", hash)
	}
	if !CheckPassword(hash, "correct horse") {
		t.Fatal("CheckPassword rejected the right password")
	}
	if CheckPassword(hash, "wrong horse!") {
		t.Fatal("CheckPassword accepted a wrong password")
	}
}

func TestCheckPasswordAcceptsHashesFromEarlierVersions(t *testing.T) {
	salt := []byte("0123456789abcdef")
	digest, err := pbkdf2.Key(sha256.New, "correct horse", salt, passwordIterations, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	legacy := base64.RawStdEncoding.EncodeToString(salt) + "." + base64.RawStdEncoding.EncodeToString(digest)
	if !CheckPassword(legacy, "correct horse") {
		t.Fatal("CheckPassword rejected a legacy hash with the right password")
	}
	if CheckPassword(legacy, "wrong horse!") {
		t.Fatal("CheckPassword accepted a legacy hash with a wrong password")
	}
}

func TestCheckPasswordHonorsStoredIterations(t *testing.T) {
	salt := []byte("0123456789abcdef")
	digest, err := pbkdf2.Key(sha256.New, "correct horse", salt, 1000, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawStdEncoding.EncodeToString
	if !CheckPassword("pbkdf2-sha256$1000$"+enc(salt)+"$"+enc(digest), "correct horse") {
		t.Fatal("CheckPassword ignored the iteration count in the hash")
	}
	for _, bad := range []string{
		"pbkdf2-sha256$0$" + enc(salt) + "$" + enc(digest),
		"pbkdf2-sha256$99999999$" + enc(salt) + "$" + enc(digest),
		"pbkdf2-sha256$1000$" + enc(salt),
		"pbkdf2-sha256$x$" + enc(salt) + "$" + enc(digest),
		"",
	} {
		if CheckPassword(bad, "correct horse") {
			t.Errorf("CheckPassword(%q) = true, want false", bad)
		}
	}
}
