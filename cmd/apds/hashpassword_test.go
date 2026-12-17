package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/tbxark/apds/internal/pkg/access"
)

func TestHashPasswordReadsStdin(t *testing.T) {
	stdin = strings.NewReader("correct horse battery\n")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"hash-password"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit = %d, stderr %q", code, stderr.String())
	}
	hash := strings.TrimSpace(stdout.String())
	if !access.CheckAdminPassword(hash, "correct horse battery") || access.CheckAdminPassword(hash, "correct horse") {
		t.Fatalf("hash %q does not verify the input password", hash)
	}
	if err := access.ValidAdminHash(hash); err != nil {
		t.Fatal(err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestHashPasswordGenerate(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"hash-password", "--generate"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit = %d, stderr %q", code, stderr.String())
	}
	password := strings.TrimSpace(strings.TrimPrefix(stderr.String(), "generated password:"))
	if len(password) < 20 || !access.CheckAdminPassword(strings.TrimSpace(stdout.String()), password) {
		t.Fatalf("generated password %q does not match hash %q", password, stdout.String())
	}
}

func TestHashPasswordRejectsBadInput(t *testing.T) {
	for name, input := range map[string]string{"short": "short\n", "empty": "", "long": strings.Repeat("a", 73) + "\n"} {
		stdin = strings.NewReader(input)
		var stdout bytes.Buffer
		if code := run([]string{"hash-password"}, &stdout, &bytes.Buffer{}); code != exitUsage || stdout.Len() != 0 {
			t.Errorf("%s: exit = %d, stdout %q; want usage error and no hash", name, code, stdout.String())
		}
	}
	if code := run([]string{"hash-password", "--bogus"}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitUsage {
		t.Errorf("unknown flag exit = %d, want %d", code, exitUsage)
	}
}
