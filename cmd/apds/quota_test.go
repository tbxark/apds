package main

import (
	"bytes"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/apds/internal/config"
)

func TestPendingUploadsAreBounded(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	base, stop := startServerWith(t, t.TempDir(), address, func(conf *config.Distribution) {
		conf.Upload.MaxPendingPerToken = 2
		conf.Upload.MaxPendingTotal = 3
	})
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	first := createProject(t, admin, base, "First", 1, "com.example.demo", "")
	second := createProject(t, admin, base, "Second", 2, "com.example.helloworld", "")
	_, tokenA := issueToken(t, admin, base, first, "a")
	_, tokenB := issueToken(t, admin, base, second, "b")
	asA := map[string]string{"Authorization": "Bearer " + tokenA}
	asB := map[string]string{"Authorization": "Bearer " + tokenB}
	create := func(project, file string, headers map[string]string, status int) []byte {
		t.Helper()
		_, body := request(t, http.DefaultClient, "POST", base+"/v1/builds/uploads", jsonBody(t, map[string]string{"project_id": project, "file_name": file}), status, headers)
		return body
	}

	// One token cannot hold more than its own share.
	grantA := dataOf[uploadGrant](t, create(first, "a.ipa", asA, 200))
	create(first, "a.ipa", asA, 200)
	body := create(first, "a.ipa", asA, 429)
	if !bytes.Contains(body, []byte(`"code":2009`)) {
		t.Fatalf("per-token refusal = %s", body)
	}

	// Another token has its own share, but everyone shares the total.
	create(second, "b.apk", asB, 200)
	create(second, "b.apk", asB, 429)
	_, staged := request(t, admin, "POST", base+"/v1/builds/uploads", jsonBody(t, map[string]string{"file_name": "quick.ipa"}), 429, nil)
	if !bytes.Contains(staged, []byte(`"code":2009`)) {
		t.Fatalf("staged refusal = %s", staged)
	}

	// Finalizing frees a slot.
	ipa := filepath.Join(t.TempDir(), "demo.ipa")
	writeIPA(t, ipa)
	raw, err := os.ReadFile(ipa)
	if err != nil {
		t.Fatal(err)
	}
	request(t, http.DefaultClient, "PUT", grantA.URL, string(raw), 200, map[string]string{"Content-Type": "application/octet-stream"})
	request(t, http.DefaultClient, "POST", base+"/v1/builds/uploads/"+grantA.ID+"/finalize", "", 200, asA)
	extra := dataOf[uploadGrant](t, create(first, "a.ipa", asA, 200))

	// So does deleting a pending upload.
	create(first, "a.ipa", asA, 429)
	assertHTTP(t, admin, "DELETE", base+"/v1/builds/"+extra.ID, "", 200)
	create(first, "a.ipa", asA, 200)
}

// Uploads that fail never hold a token's pending slot: the server discards a
// package it rejects, and the CLI cancels an upload it gives up on.
func TestFailedUploadsGiveBackTheirPendingSlot(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	base, stop := startServerWith(t, t.TempDir(), address, func(conf *config.Distribution) {
		conf.Upload.MaxPendingPerToken = 1
		conf.Upload.MaxBytes = 300 // smaller than the test package
	})
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	project := createProject(t, admin, base, "Demo", 1, "com.example.demo", "")
	_, tok := issueToken(t, admin, base, project, "ci")
	auth := map[string]string{"Authorization": "Bearer " + tok}
	create := func(status int) uploadGrant {
		t.Helper()
		_, body := request(t, http.DefaultClient, "POST", base+"/v1/builds/uploads", jsonBody(t, map[string]string{"file_name": "a.ipa"}), status, auth)
		if status != 200 {
			return uploadGrant{}
		}
		return dataOf[uploadGrant](t, body)
	}

	// The server discards a package it cannot parse.
	bad := create(200)
	request(t, http.DefaultClient, "PUT", bad.URL, "not a zip archive", 200, map[string]string{"Content-Type": "application/octet-stream"})
	request(t, http.DefaultClient, "POST", base+"/v1/builds/uploads/"+bad.ID+"/finalize", "", 400, auth)

	// A token cancels its own upload.
	open := create(200)
	create(429)
	request(t, http.DefaultClient, "POST", base+"/v1/builds/uploads/"+open.ID+"/cancel", "", 200, auth)

	// The CLI cancels the upload when it gives up after the grant: here the
	// package is over the server's size limit.
	ipa := filepath.Join(t.TempDir(), "demo.ipa")
	writeIPA(t, ipa)
	if out := cliUpload(t, base, tok, ipa, exitFail); !strings.Contains(out, "upload limit") {
		t.Fatalf("CLI error = %q, want the size limit", out)
	}
	create(200)
}

func TestUploadRejectsOverlongNotesBeforeSending(t *testing.T) {
	ipa := filepath.Join(t.TempDir(), "demo.ipa")
	writeIPA(t, ipa)
	// No server is listening: the notes must be refused before any request.
	out := cliUploadWithArgs(t, "http://127.0.0.1:1", "x", []string{"--notes", strings.Repeat("n", 4001), ipa}, exitUsage)
	if !strings.Contains(out, "limit is 4000") {
		t.Fatalf("CLI error = %q, want the notes limit", out)
	}
}
