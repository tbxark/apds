package mount

import (
	"net/url"
	"strings"
	"testing"

	databasev1 "github.com/tbxark/apds/api/database/v1"
)

func TestDownloadLinksFollowTheRequestHost(t *testing.T) {
	env := newUpdateTestEnv(t)
	const id = "11111111-1111-4111-8111-111111111111"
	env.publish(t, id, "1.3.0", "50", databasev1.BuildStatus_BUILD_STATUS_READY, 1766000000)

	for host, base := range map[string]string{
		"dist.example.com": "https://dist.example.com",
		"get.example.net":  "https://get.example.net",
		"GET.example.net":  "https://get.example.net",
		"evil.example.org": "https://dist.example.com", // not configured
	} {
		plist := env.getAt(t, host, "/get/"+id+"/app.plist")
		if want := base + "/files/builds/" + id + "/app.ipa"; !strings.Contains(plist, want) {
			t.Errorf("%s: plist lacks %s:\n%s", host, want, plist)
		}

		page := env.getAt(t, host, "/get/"+id)
		manifest := url.QueryEscape(base + "/get/" + id + "/app.plist")
		if !strings.Contains(page, manifest) {
			t.Errorf("%s: install page lacks manifest %s", host, manifest)
		}
		if strings.Contains(page, "evil.example.org") {
			t.Errorf("%s: install page leaked the request host", host)
		}
		if want := `href="` + base + `/udid"`; !strings.Contains(page, want) {
			t.Errorf("%s: install page lacks UDID link %s", host, want)
		}
		udidPage := env.getAt(t, host, "/udid")
		if want := base + "/udid/profile.mobileconfig"; !strings.Contains(udidPage, want) {
			t.Errorf("%s: UDID page lacks %s", host, want)
		}
		if profile := env.getAt(t, host, "/udid/profile.mobileconfig"); !strings.Contains(profile, base+"/udid/callback") {
			t.Errorf("%s: profile callback is not on %s:\n%s", host, base, profile)
		}

		body := env.getAt(t, host, "/updates?platform=ios&bundle_id=com.example.demo&bundle_version=1.0.0&build_number=1")
		for _, want := range []string{base + "/get/" + id, base + "/icons/" + id} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: update response lacks %s: %s", host, want, body)
			}
		}
	}
}
