package main

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tbxark/apds/internal/config"
)

func TestManualBuildCleanup(t *testing.T) {
	base, stop := startServer(t, t.TempDir())
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)

	// No max_builds: nothing is pruned automatically.
	project := createProject(t, admin, base, "Cleanup iOS", 1, "com.example.demo", "")
	_, token := issueToken(t, admin, base, project, "ci-bot")
	ipa := filepath.Join(t.TempDir(), "Cleanup.ipa")
	var links []string
	for i, version := range []string{"1.0.0", "1.0.1", "1.0.2"} {
		writeIPAWithIcon(t, ipa, version, strconv.Itoa(101+i))
		links = append(links, cliUploadWithArgs(t, base, token, []string{ipa}, exitOK))
	}
	anonymous := browser(t)
	for _, link := range links {
		assertHTTP(t, anonymous, "GET", link, "", 200)
	}

	endpoint := base + "/v1/projects/" + project + "/builds/cleanup"
	assertHTTP(t, admin, "POST", endpoint, `{"keep_latest":0}`, 400)
	assertHTTP(t, admin, "POST", base+"/v1/projects/999999/builds/cleanup", `{"keep_latest":1}`, 404)
	for _, link := range links {
		assertHTTP(t, anonymous, "GET", link, "", 200)
	}

	_, resp := request(t, admin, "POST", endpoint, `{"keep_latest":1}`, 200, nil)
	if removed := dataOf[struct {
		RemovedCount int64 `json:"removed_count"`
	}](t, resp).RemovedCount; removed != 2 {
		t.Fatalf("removed_count = %d, want 2", removed)
	}
	assertHTTP(t, anonymous, "GET", links[0], "", 404)
	assertHTTP(t, anonymous, "GET", links[1], "", 404)
	assertHTTP(t, anonymous, "GET", links[2], "", 200)

	// Nothing left over the limit: a repeat is a no-op.
	_, resp = request(t, admin, "POST", endpoint, `{"keep_latest":1}`, 200, nil)
	if removed := dataOf[struct {
		RemovedCount int64 `json:"removed_count"`
	}](t, resp).RemovedCount; removed != 0 {
		t.Fatalf("repeat removed_count = %d, want 0", removed)
	}
}

// Several quick uploads of the same new app finalize at once. One creates the
// project; the others hit the unique constraint and must get a conflict
// instead of hanging on the single-connection database pool.
func TestConcurrentQuickFinalizeOfSameAppConflicts(t *testing.T) {
	base, stop := startServer(t, t.TempDir())
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	ipa := filepath.Join(t.TempDir(), "Demo.ipa")
	writeIPAWithIcon(t, ipa, "1.0.0", "101")
	body, err := os.ReadFile(ipa)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 8)
	for i := range ids {
		grant := createUpload(t, admin, base, "", "Demo.ipa", nil)
		request(t, http.DefaultClient, "PUT", grant.URL, string(body), 200, map[string]string{"Content-Type": "application/octet-stream"})
		ids[i] = grant.ID
	}
	statuses := make([]int, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			payload := jsonBody(t, map[string]any{
				"expect_new_project": true,
				"create_project":     map[string]string{"name": "Demo", "slug": fmt.Sprintf("demo-%d", i)},
			})
			req, _ := http.NewRequest("POST", base+"/v1/builds/uploads/"+id+"/finalize", strings.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			resp, err := admin.Do(req)
			if err != nil {
				statuses[i] = -1
				return
			}
			_ = resp.Body.Close()
			statuses[i] = resp.StatusCode
		}()
	}
	wg.Wait()
	ok, conflict := 0, 0
	for _, s := range statuses {
		switch s {
		case 200:
			ok++
		case 409:
			conflict++
		}
	}
	if ok != 1 || conflict != len(ids)-1 {
		t.Fatalf("finalize statuses = %v, want one 200 and the rest 409", statuses)
	}
}

func TestHealthCommand(t *testing.T) {
	t.Setenv("APDS_SERVER", "")
	base, stop := startServer(t, t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := run([]string{"health", "--server", base}, &stdout, &stderr); code != exitOK || strings.TrimSpace(stdout.String()) != "ok" {
		t.Fatalf("health exit = %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stop()
	if code := run([]string{"health", "--server", base}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitFail {
		t.Fatalf("health against a stopped server exit = %d, want %d", code, exitFail)
	}
	if code := run([]string{"health"}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitUsage {
		t.Fatalf("health without a server exit = %d, want %d", code, exitUsage)
	}
}

func TestDeletingBuildRemovesItsStorageDirectory(t *testing.T) {
	dir := t.TempDir()
	base, stop := startServer(t, dir)
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	project := createProject(t, admin, base, "Demo iOS", 1, "com.example.demo", "")
	ipa := filepath.Join(t.TempDir(), "Demo.ipa")
	writeIPAWithIcon(t, ipa, "1.0.0", "101")
	install := adminUpload(t, admin, base, project, ipa)
	buildDir := filepath.Join(dir, "uploads", "builds", filepath.Base(install))
	if entries, err := os.ReadDir(buildDir); err != nil || len(entries) == 0 {
		t.Fatalf("build directory %s = %v, %v; want files", buildDir, entries, err)
	}
	assertHTTP(t, admin, "DELETE", base+"/v1/builds/"+filepath.Base(install), "", 200)
	if _, err := os.Stat(buildDir); !os.IsNotExist(err) {
		t.Fatalf("build directory still exists after delete: %v", err)
	}
}

func TestProjectSlugNotesRetentionIconAndBatchDelete(t *testing.T) {
	base, stop := startServer(t, t.TempDir())
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)

	// Create project with custom slug, description, and max_builds=2.
	_, createdResp := request(t, admin, "POST", base+"/v1/projects", jsonBody(t, map[string]any{
		"name":        "Demo iOS",
		"description": "Internal QA builds",
		"slug":        "demo-qa",
		"platform":    1,
		"bundle_id":   "com.example.demo",
		"max_builds":  2,
	}), 200, nil)
	created := dataOf[struct {
		Project struct {
			ID         string `json:"id"`
			Slug       string `json:"slug"`
			ProjectURL string `json:"project_url"`
		}
	}](t, createdResp).Project
	if created.Slug != "demo-qa" || created.ProjectURL != base+"/p/demo-qa" {
		t.Fatalf("unexpected project slug/url: %+v", created)
	}

	// Duplicate slug should return 409.
	assertHTTP(t, admin, "POST", base+"/v1/projects", jsonBody(t, map[string]any{
		"name":      "Other Android",
		"slug":      "demo-qa",
		"platform":  2,
		"bundle_id": "com.example.other",
	}), 409)

	// Empty project fixed page should render friendly empty state.
	anonymous := browser(t)
	_, emptyPage := request(t, anonymous, "GET", base+"/p/demo-qa", "", 200, nil)
	if !bytes.Contains(emptyPage, []byte("No published builds yet")) {
		t.Fatalf("expected empty project page, got: %.300s", emptyPage)
	}

	_, token := issueToken(t, admin, base, created.ID, "ci-bot")
	ipa := filepath.Join(t.TempDir(), "Demo.ipa")
	writeIPAWithIcon(t, ipa, "1.0.0", "101")
	first := cliUploadWithArgs(t, base, token, []string{"--notes", "First beta", ipa}, exitOK)

	notesFile := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(notesFile, []byte("Second beta fixes crash"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeIPAWithIcon(t, ipa, "1.0.1", "102")
	second := cliUploadWithArgs(t, base, token, []string{"--notes-file", notesFile, ipa}, exitOK)

	// Third upload should prune the first build because max_builds=2.
	writeIPAWithIcon(t, ipa, "1.0.2", "103")
	third := cliUploadWithArgs(t, base, token, []string{"--notes", "Third release candidate", ipa}, exitOK)

	assertHTTP(t, anonymous, "GET", first, "", 404)
	assertHTTP(t, anonymous, "GET", second, "", 200)
	assertHTTP(t, anonymous, "GET", third, "", 200)

	// Verify /p/demo-qa shows latest version + history + Chinese when Accept-Language: zh-CN.
	_, projPageEN := request(t, anonymous, "GET", base+"/p/demo-qa", "", 200, nil)
	if !bytes.Contains(projPageEN, []byte("1.0.2")) || !bytes.Contains(projPageEN, []byte("103")) || !bytes.Contains(projPageEN, []byte("Third release candidate")) {
		t.Fatalf("project page missing latest metadata: %.500s", projPageEN)
	}
	if !bytes.Contains(projPageEN, []byte("Version History")) || !bytes.Contains(projPageEN, []byte("1.0.1")) {
		t.Fatalf("project page missing collapsible history: %.500s", projPageEN)
	}
	_, projPageZH := request(t, anonymous, "GET", base+"/p/demo-qa", "", 200, map[string]string{"Accept-Language": "zh-CN,zh;q=0.9"})
	if !bytes.Contains(projPageZH, []byte("立即安装")) {
		t.Fatalf("expected Chinese install CTA on zh-CN request")
	}

	// Verify extracted app icon is served with image/png.
	thirdID := filepath.Base(third)
	iconHeader, iconBytes := request(t, anonymous, "GET", base+"/icons/"+thirdID, "", 200, nil)
	if !strings.HasPrefix(iconHeader.Get("Content-Type"), "image/png") || len(iconBytes) < 16 {
		t.Fatalf("unexpected icon response: ct=%q len=%d", iconHeader.Get("Content-Type"), len(iconBytes))
	}

	// Verify package download increments download_count.
	assertHTTP(t, anonymous, "GET", base+"/files/builds/"+thirdID+"/app.ipa", "", 200)
	_, buildResp := request(t, admin, "GET", base+"/v1/builds/"+thirdID, "", 200, nil)
	buildInfo := dataOf[struct {
		Build struct {
			BuildNumber   string `json:"build_number"`
			ReleaseNotes  string `json:"release_notes"`
			IconURL       string `json:"icon_url"`
			DownloadCount int64  `json:"download_count"`
			UploadSource  string `json:"upload_source"`
		}
	}](t, buildResp).Build
	if buildInfo.BuildNumber != "103" || buildInfo.ReleaseNotes != "Third release candidate" ||
		buildInfo.IconURL != "/icons/"+thirdID || buildInfo.DownloadCount != 1 || buildInfo.UploadSource != "ci-bot" {
		t.Fatalf("unexpected build metadata: %+v", buildInfo)
	}

	// Edit release notes via PATCH /v1/builds/{upload_id}.
	_, patchResp := request(t, admin, "PATCH", base+"/v1/builds/"+thirdID, `{"release_notes":"Edited changelog"}`, 200, nil)
	patched := dataOf[struct {
		Build struct {
			ReleaseNotes string `json:"release_notes"`
		}
	}](t, patchResp).Build
	if patched.ReleaseNotes != "Edited changelog" {
		t.Fatalf("patched release notes = %q", patched.ReleaseNotes)
	}

	// Search project builds by release notes query.
	_, filteredResp := request(t, admin, "GET", base+"/v1/projects/"+created.ID+"/builds?query=Edited&status=ready", "", 200, nil)
	filtered := dataOf[struct {
		Builds    []json.RawMessage `json:"builds"`
		TotalSize int64             `json:"total_size"`
	}](t, filteredResp)
	if len(filtered.Builds) != 1 || filtered.TotalSize != 1 {
		t.Fatalf("filtered builds = %+v", filtered)
	}

	// Update project metadata and slug.
	_, updateResp := request(t, admin, "PUT", base+"/v1/projects/"+created.ID, jsonBody(t, map[string]any{
		"name":        "Demo iOS Renamed",
		"description": "Updated description",
		"slug":        "demo-ios-v2",
		"max_builds":  5,
	}), 200, nil)
	updatedProj := dataOf[struct {
		Project struct {
			Name       string `json:"name"`
			Slug       string `json:"slug"`
			BuildCount int64  `json:"build_count"`
		}
	}](t, updateResp).Project
	if updatedProj.Name != "Demo iOS Renamed" || updatedProj.Slug != "demo-ios-v2" || updatedProj.BuildCount != 2 {
		t.Fatalf("updated project = %+v", updatedProj)
	}
	assertHTTP(t, anonymous, "GET", base+"/p/demo-qa", "", 404)
	assertHTTP(t, anonymous, "GET", base+"/p/demo-ios-v2", "", 200)

	// Batch delete one build, then force delete the project with remaining build.
	secondID := filepath.Base(second)
	_, batchResp := request(t, admin, "POST", base+"/v1/builds/batch-delete", jsonBody(t, map[string]any{
		"upload_ids": []string{secondID},
	}), 200, nil)
	deleted := dataOf[struct {
		DeletedUploadIDs []string `json:"deleted_upload_ids"`
	}](t, batchResp).DeletedUploadIDs
	if len(deleted) != 1 || deleted[0] != secondID {
		t.Fatalf("batch delete = %+v", deleted)
	}
	assertHTTP(t, admin, "DELETE", base+"/v1/projects/"+created.ID, "", 409)
	assertHTTP(t, admin, "DELETE", base+"/v1/projects/"+created.ID+"?force=true", "", 200)
	assertHTTP(t, anonymous, "GET", third, "", 404)
}

func TestProjectWebhookTestAndPublishDelivery(t *testing.T) {
	type receivedHook struct {
		Event     string
		Signature string
		Body      []byte
	}
	received := make(chan receivedHook, 4)
	hookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- receivedHook{
			Event:     r.Header.Get("X-APDS-Event"),
			Signature: r.Header.Get("X-APDS-Signature"),
			Body:      body,
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hookServer.Close()

	// The hook server listens on loopback, which webhooks may not reach by default.
	base, stop := startServerTuned(t, t.TempDir(), func(conf *config.Distribution) { conf.Webhook.AllowPrivate = true })
	defer stop()
	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)

	projectID := createProject(t, admin, base, "Hook App", 1, "com.example.demo", "")
	const secret = "super-secret-signing-key"
	assertHTTP(t, admin, "PUT", base+"/v1/projects/"+projectID, jsonBody(t, map[string]any{
		"name":           "Hook App",
		"slug":           "hook-app",
		"webhook_url":    hookServer.URL,
		"webhook_secret": secret,
	}), 200)

	// Synchronous webhook test endpoint.
	_, testResp := request(t, admin, "POST", base+"/v1/projects/"+projectID+"/webhook/test", `{}`, 200, nil)
	testOut := dataOf[struct {
		StatusCode      int32  `json:"status_code"`
		ResponseSnippet string `json:"response_snippet"`
	}](t, testResp)
	if testOut.StatusCode != 202 || !strings.Contains(testOut.ResponseSnippet, `"ok":true`) {
		t.Fatalf("unexpected webhook test response: %+v", testOut)
	}
	hook := <-received
	if hook.Event != "webhook.test" || !verifyHMAC(hook.Body, secret, hook.Signature) {
		t.Fatalf("invalid test webhook event/signature: event=%q sig=%q", hook.Event, hook.Signature)
	}

	// Publishing a build triggers async build.published webhook.
	ipa := filepath.Join(t.TempDir(), "Demo.ipa")
	writeIPAWithIcon(t, ipa, "2.0.0", "200")
	_, token := issueToken(t, admin, base, projectID, "ci")
	cliUploadWithArgs(t, base, token, []string{"--notes", "Webhook release", ipa}, exitOK)

	select {
	case pubHook := <-received:
		if pubHook.Event != "build.published" || !verifyHMAC(pubHook.Body, secret, pubHook.Signature) {
			t.Fatalf("invalid publish webhook: event=%q sig=%q", pubHook.Event, pubHook.Signature)
		}
		if !bytes.Contains(pubHook.Body, []byte("Webhook release")) || !bytes.Contains(pubHook.Body, []byte("/p/hook-app")) {
			t.Fatalf("publish webhook payload missing fields: %s", pubHook.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for build.published webhook")
	}
}

func TestRestartPersistenceProtectedIconAndOverview(t *testing.T) {
	dir := t.TempDir()
	base, stop := startServer(t, dir)

	admin := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)
	projectID := createProject(t, admin, base, "Locked App", 1, "com.example.demo", "secret-download-pw")
	ipa := filepath.Join(t.TempDir(), "Demo.ipa")
	writeIPAWithIcon(t, ipa, "3.1.0", "31")
	installURL := adminUpload(t, admin, base, projectID, ipa)
	uploadID := filepath.Base(installURL)

	// Protected icon must reject anonymous caller, allow admin session, and allow unlocked tester.
	anonymous, tester := browser(t), browser(t)
	assertHTTP(t, anonymous, "GET", base+"/icons/"+uploadID, "", 403)
	assertHTTP(t, admin, "GET", base+"/icons/"+uploadID, "", 200)

	// Unlock via /p/<slug>.
	_, projectsResp := request(t, admin, "GET", base+"/v1/projects", "", 200, nil)
	slug := dataOf[struct {
		Projects []struct {
			Slug string `json:"slug"`
		}
	}](t, projectsResp).Projects[0].Slug
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	request(t, tester, "POST", base+"/p/"+slug, "password=secret-download-pw", 303, form)
	assertHTTP(t, tester, "GET", base+"/icons/"+uploadID, "", 200)

	// Check overview & manual sweep.
	_, ovResp := request(t, admin, "GET", base+"/v1/system/overview", "", 200, nil)
	ov := dataOf[struct {
		ProjectCount    int64             `json:"project_count"`
		ReadyBuildCount int64             `json:"ready_build_count"`
		RecentBuilds    []json.RawMessage `json:"recent_builds"`
	}](t, ovResp)
	if ov.ProjectCount != 1 || ov.ReadyBuildCount != 1 || len(ov.RecentBuilds) != 1 {
		t.Fatalf("unexpected overview: %+v", ov)
	}
	assertHTTP(t, admin, "POST", base+"/v1/system/sweep", "", 200)

	// Restart server on the same data directory and same address!
	addr := strings.TrimPrefix(base, "http://")
	stop()
	base2, stop2 := startServerAt(t, dir, addr)
	defer stop2()

	// Admin session cookie must survive restart.
	assertHTTP(t, admin, "GET", base2+"/auth/session", "", 204)
	assertHTTP(t, admin, "GET", base2+"/v1/projects", "", 200)

	// Tester's project unlock cookie must ALSO survive restart (persisted signing key).
	_, unlockedAfterRestart := request(t, tester, "GET", base2+"/p/"+slug, "", 200, nil)
	if bytes.Contains(unlockedAfterRestart, []byte("Download password")) || !bytes.Contains(unlockedAfterRestart, []byte("3.1.0")) {
		t.Fatalf("tester unlock did not survive restart: %.400s", unlockedAfterRestart)
	}
}

func TestQuickUploadStagedFlow(t *testing.T) {
	dir := t.TempDir()
	base, stop := startServer(t, dir)
	defer stop()

	admin := browser(t)
	anonymous := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)

	// 1) Quick upload with 0 projects: create staged upload -> PUT -> inspect -> finalize with new project (custom slug + password).
	ipa1 := filepath.Join(t.TempDir(), "Demo-1.0.ipa")
	writeIPAWithIcon(t, ipa1, "1.0.0", "10")
	raw1, err := os.ReadFile(ipa1)
	if err != nil {
		t.Fatal(err)
	}

	staged1 := createUpload(t, admin, base, "", "Demo-1.0.ipa", nil)
	// Staged upload must not be publicly downloadable before finalize.
	assertHTTP(t, anonymous, "GET", base+"/get/"+staged1.ID, "", 404)
	assertHTTP(t, anonymous, "GET", base+"/files/builds/"+staged1.ID+"/app.ipa", "", 404)

	request(t, anonymous, "PUT", staged1.URL, string(raw1), 200, map[string]string{"Content-Type": "application/octet-stream"})

	_, inspectBody := request(t, admin, "POST", base+"/v1/builds/uploads/"+staged1.ID+"/inspect", "", 200, nil)
	inspected := dataOf[struct {
		UploadID string `json:"upload_id"`
		Package  struct {
			Platform      int    `json:"platform"`
			AppTitle      string `json:"app_title"`
			BundleID      string `json:"bundle_id"`
			BundleVersion string `json:"bundle_version"`
			BuildNumber   string `json:"build_number"`
			FileSize      int64  `json:"file_size"`
			IconDataURL   string `json:"icon_data_url"`
		} `json:"package"`
		MatchedProject *struct {
			ID string `json:"id"`
		} `json:"matched_project"`
		SuggestedSlug string `json:"suggested_slug"`
	}](t, inspectBody)
	if inspected.UploadID != staged1.ID || inspected.Package.BundleID != "com.example.demo" || inspected.Package.BundleVersion != "1.0.0" {
		t.Fatalf("unexpected inspect response: %+v", inspected)
	}
	if !strings.HasPrefix(inspected.Package.IconDataURL, "data:image/png;base64,") {
		t.Fatalf("expected icon data URL, got %q", inspected.Package.IconDataURL)
	}
	if inspected.MatchedProject != nil {
		t.Fatalf("expected no matched project with 0 projects, got %+v", inspected.MatchedProject)
	}
	if inspected.SuggestedSlug == "" {
		t.Fatal("expected non-empty suggested_slug")
	}

	// Finalize creates project with custom name, slug, password, and release notes.
	_, finBody := request(t, admin, "POST", base+"/v1/builds/uploads/"+staged1.ID+"/finalize", jsonBody(t, map[string]any{
		"release_notes":      "First quick release",
		"expect_new_project": true,
		"create_project": map[string]string{
			"name":     "Quick Demo",
			"slug":     "quick-demo",
			"password": "secret-password-1",
		},
	}), 200, nil)
	fin1 := dataOf[struct {
		InstallURL     string `json:"install_url"`
		ProjectCreated bool   `json:"project_created"`
		Build          struct {
			UploadID     string `json:"upload_id"`
			ReleaseNotes string `json:"release_notes"`
			IconURL      string `json:"icon_url"`
		} `json:"build"`
		Project struct {
			ID                string `json:"id"`
			Name              string `json:"name"`
			Slug              string `json:"slug"`
			ProjectURL        string `json:"project_url"`
			PasswordProtected bool   `json:"password_protected"`
		} `json:"project"`
	}](t, finBody)
	if !fin1.ProjectCreated || fin1.Project.Slug != "quick-demo" || !fin1.Project.PasswordProtected {
		t.Fatalf("unexpected finalize result: %+v", fin1)
	}
	if fin1.Build.ReleaseNotes != "First quick release" || fin1.Build.IconURL == "" {
		t.Fatalf("unexpected build in finalize result: %+v", fin1.Build)
	}

	// Password gate works on the auto-created project's short link.
	_, lockedHTML := request(t, anonymous, "GET", base+"/p/quick-demo", "", 200, nil)
	if !bytes.Contains(lockedHTML, []byte("Download password")) {
		t.Fatalf("expected password prompt for protected quick project: %.300s", lockedHTML)
	}

	// 2) Second quick upload for the same (ios, com.example.demo): inspect matches existing project,
	// expect_new_project=true returns 409 without deleting staged upload, then normal finalize succeeds.
	ipa2 := filepath.Join(t.TempDir(), "Demo-1.1.ipa")
	writeIPAWithIcon(t, ipa2, "1.1.0", "11")
	raw2, err := os.ReadFile(ipa2)
	if err != nil {
		t.Fatal(err)
	}
	staged2 := createUpload(t, admin, base, "", "Demo-1.1.ipa", nil)
	request(t, anonymous, "PUT", staged2.URL, string(raw2), 200, map[string]string{"Content-Type": "application/octet-stream"})

	// CLI bearer token must be forbidden from inspect, cancel, and finalizing admin staged uploads.
	_, cliToken := issueToken(t, admin, base, fin1.Project.ID, "ci")
	bearer := map[string]string{"Authorization": "Bearer " + cliToken}
	request(t, anonymous, "POST", base+"/v1/builds/uploads/"+staged2.ID+"/inspect", "", 403, bearer)
	request(t, anonymous, "POST", base+"/v1/builds/uploads/"+staged2.ID+"/cancel", "", 403, bearer)
	request(t, anonymous, "POST", base+"/v1/builds/uploads/"+staged2.ID+"/finalize", "", 403, bearer)

	_, inspectBody2 := request(t, admin, "POST", base+"/v1/builds/uploads/"+staged2.ID+"/inspect", "", 200, nil)
	inspected2 := dataOf[struct {
		MatchedProject *struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"matched_project"`
	}](t, inspectBody2)
	if inspected2.MatchedProject == nil || inspected2.MatchedProject.ID != fin1.Project.ID {
		t.Fatalf("expected matched project %s, got %+v", fin1.Project.ID, inspected2.MatchedProject)
	}

	// Simulate race where caller expected new project -> 409, staged upload preserved.
	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads/"+staged2.ID+"/finalize", jsonBody(t, map[string]any{
		"expect_new_project": true,
		"create_project":     map[string]string{"name": "Conflict"},
	}), 409)

	// Normal finalize attaches build to the matched existing project.
	_, finBody2 := request(t, admin, "POST", base+"/v1/builds/uploads/"+staged2.ID+"/finalize", jsonBody(t, map[string]any{
		"release_notes": "Second quick release",
	}), 200, nil)
	fin2 := dataOf[struct {
		ProjectCreated bool `json:"project_created"`
		Project        struct {
			ID string `json:"id"`
		} `json:"project"`
	}](t, finBody2)
	if fin2.ProjectCreated || fin2.Project.ID != fin1.Project.ID {
		t.Fatalf("expected matched project without creating new one: %+v", fin2)
	}

	// 3) Cancel staged upload cleans up artifact and is idempotent.
	staged3 := createUpload(t, admin, base, "", "Cancel.ipa", nil)
	request(t, anonymous, "PUT", staged3.URL, string(raw1), 200, map[string]string{"Content-Type": "application/octet-stream"})
	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads/"+staged3.ID+"/cancel", "", 200)
	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads/"+staged3.ID+"/cancel", "", 200)
	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads/"+staged3.ID+"/inspect", "", 404)
	if _, err := os.Stat(filepath.Join(dir, "uploads", "builds", staged3.ID, "app.ipa")); !os.IsNotExist(err) {
		t.Fatalf("cancelled staged artifact still exists: %v", err)
	}

	// 4) Invalid package uploaded to staged upload fails inspect with 400 and cleans up file.
	stagedBad := createUpload(t, admin, base, "", "Broken.ipa", nil)
	request(t, anonymous, "PUT", stagedBad.URL, "not-a-zip-archive", 200, map[string]string{"Content-Type": "application/octet-stream"})
	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads/"+stagedBad.ID+"/inspect", "", 400)
	if _, err := os.Stat(filepath.Join(dir, "uploads", "builds", stagedBad.ID, "app.ipa")); !os.IsNotExist(err) {
		t.Fatalf("invalid staged artifact still exists: %v", err)
	}
}

func cliUploadWithArgs(t *testing.T, base, token string, uploadArgs []string, want int) string {
	t.Helper()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"--server", base, "--token-file", tokenFile, "upload"}, uploadArgs...)
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	if code != want {
		t.Fatalf("upload exit = %d, want %d: %s", code, want, stderr.String())
	}
	if want == exitOK {
		return strings.TrimSpace(stdout.String())
	}
	return stderr.String()
}

func writeIPAWithIcon(t *testing.T, path, version, buildNumber string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	zw := zip.NewWriter(file)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.example.demo</string>
<key>CFBundleDisplayName</key><string>Demo App</string>
<key>CFBundleShortVersionString</key><string>` + version + `</string>
<key>CFBundleVersion</key><string>` + buildNumber + `</string>
</dict></plist>`
	entry, err := zw.Create("Payload/Demo.app/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(plist)); err != nil {
		t.Fatal(err)
	}
	iconEntry, err := zw.Create("Payload/Demo.app/AppIcon60x60@2x.png")
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 180, B: 120, A: 255})
		}
	}
	if err := png.Encode(iconEntry, img); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func verifyHMAC(body []byte, secret, got string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(got))
}

func TestProvisionDevicesFromStagedUpload(t *testing.T) {
	base, stop := startServer(t, t.TempDir())
	defer stop()
	admin := browser(t)
	anonymous := browser(t)
	assertHTTP(t, admin, "POST", base+"/auth/login", adminLogin, 204)

	ipa := filepath.Join(t.TempDir(), "AdHoc.ipa")
	writeIPAWithProvision(t, ipa)
	raw, err := os.ReadFile(ipa)
	if err != nil {
		t.Fatal(err)
	}
	staged := createUpload(t, admin, base, "", "AdHoc.ipa", nil)
	request(t, anonymous, "PUT", staged.URL, string(raw), 200, map[string]string{"Content-Type": "application/octet-stream"})

	type provision struct {
		Type    string   `json:"type"`
		Name    string   `json:"name"`
		Devices []string `json:"devices"`
	}
	want := []string{"00008030-001A2B3C4D5E802E", "A1B2C3D4E5F6A7B8C9D0E1F2A3B4C5D6E7F8A9B0"}
	check := func(label string, got provision) {
		t.Helper()
		if got.Type != "ad-hoc" || got.Name != "Demo AdHoc" || strings.Join(got.Devices, ",") != strings.Join(want, ",") {
			t.Fatalf("%s provision = %+v", label, got)
		}
	}

	_, inspectBody := request(t, admin, "POST", base+"/v1/builds/uploads/"+staged.ID+"/inspect", "", 200, nil)
	check("inspect", dataOf[struct {
		Package struct {
			Provision provision `json:"provision"`
		} `json:"package"`
	}](t, inspectBody).Package.Provision)

	assertHTTP(t, admin, "POST", base+"/v1/builds/uploads/"+staged.ID+"/finalize", jsonBody(t, map[string]any{
		"create_project": map[string]string{"name": "AdHoc Demo"},
	}), 200)

	_, provBody := request(t, admin, "GET", base+"/v1/builds/"+staged.ID+"/provision", "", 200, nil)
	check("build", dataOf[struct {
		Provision provision `json:"provision"`
	}](t, provBody).Provision)

	assertHTTP(t, anonymous, "GET", base+"/v1/builds/"+staged.ID+"/provision", "", 401)
}

func writeIPAWithProvision(t *testing.T, path string) {
	t.Helper()
	profile := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Name</key><string>Demo AdHoc</string>
<key>ProvisionedDevices</key><array>
<string>00008030-001A2B3C4D5E802E</string>
<string>A1B2C3D4E5F6A7B8C9D0E1F2A3B4C5D6E7F8A9B0</string>
</array>
<key>Entitlements</key><dict><key>get-task-allow</key><false/></dict>
</dict></plist>`
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	zw := zip.NewWriter(file)
	for _, entry := range []struct{ name, body string }{
		{"Payload/Demo.app/Info.plist", samplePlist},
		{"Payload/Demo.app/embedded.mobileprovision", "\x30\x82" + profile + "\x00"},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}
