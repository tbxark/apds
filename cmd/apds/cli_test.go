package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func writeFile(path string) error { return os.WriteFile(path, []byte("x"), 0o600) }

func TestHelpDocumentsCLI(t *testing.T) {
	for args, want := range map[string][]string{
		"--help":               {"APDS_SERVER", "APDS_TOKEN", "APDS_CONFIG", "EXIT STATUS", "upload", "hash-password"},
		"upload --help":        {"--notes", "--notes-file", "--json", "--token-file", "Examples:"},
		"hash-password -h":     {"--generate", "distribution.admin.password_hash"},
		"help upload":          {"apds upload <file>"},
		"--version":            {"apds "},
		"upload --json --help": {"install_url"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(strings.Fields(args), &stdout, &stderr); code != exitOK {
			t.Fatalf("%s: exit = %d, stderr %q", args, code, stderr.String())
		}
		for _, text := range want {
			if !strings.Contains(stdout.String(), text) {
				t.Errorf("%s: help lacks %q:\n%s", args, text, stdout.String())
			}
		}
	}
}

func TestUsageErrorsPointToHelp(t *testing.T) {
	for args, want := range map[string]string{
		"uplod":                            "Did you mean this?",
		"upload":                           "missing <file>",
		"upload a.ipa b.ipa":               "expected one file",
		"upload --nope a.ipa":              "unknown flag",
		"upload -n x --notes-file y a.ipa": "either --notes or --notes-file",
		"hash-password extra":              "takes no arguments",
	} {
		var stdout, stderr bytes.Buffer
		if code := run(strings.Fields(args), &stdout, &stderr); code != exitUsage {
			t.Errorf("%s: exit = %d, want %d", args, code, exitUsage)
		}
		if !strings.Contains(stderr.String(), want) || !strings.Contains(stderr.String(), "--help' for usage") || stdout.Len() != 0 {
			t.Errorf("%s: stdout %q, stderr %q; want %q and a help hint on stderr", args, stdout.String(), stderr.String(), want)
		}
	}
}

func TestMissingSettingsNameTheirSources(t *testing.T) {
	t.Setenv("APDS_SERVER", "")
	t.Setenv("APDS_TOKEN", "")
	t.Setenv("APDS_CONFIG", "")
	file := t.TempDir() + "/App.ipa"
	if err := writeFile(file); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir() + "/config.json"
	for args, want := range map[string]string{
		"--config " + cfg + " upload " + file:                             "APDS_SERVER",
		"--config " + cfg + " --server http://127.0.0.1:1 upload " + file: "APDS_TOKEN",
	} {
		var stderr bytes.Buffer
		if code := run(strings.Fields(args), &bytes.Buffer{}, &stderr); code != exitUsage || !strings.Contains(stderr.String(), want) {
			t.Errorf("exit = %d, stderr %q; want usage error naming %s", code, stderr.String(), want)
		}
	}
}
