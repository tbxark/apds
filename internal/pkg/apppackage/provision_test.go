package apppackage

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func profilePlist(devices []string, allDevices, taskAllow bool) []byte {
	body := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Name</key><string>Demo AdHoc</string>
<key>TeamName</key><string>Example Inc.</string>
<key>ExpirationDate</key><date>2030-01-02T03:04:05Z</date>`
	if len(devices) > 0 {
		body += "<key>ProvisionedDevices</key><array>"
		for _, id := range devices {
			body += "<string>" + id + "</string>"
		}
		body += "</array>"
	}
	if allDevices {
		body += "<key>ProvisionsAllDevices</key><true/>"
	}
	body += fmt.Sprintf("<key>Entitlements</key><dict><key>get-task-allow</key><%t/></dict></dict></plist>", taskAllow)
	// Mimic the CMS envelope: binary noise before and after the plist.
	return append(append([]byte{0x30, 0x82, 0x01, 0x00, 0xff}, body...), 0x00, 0xde, 0xad)
}

func TestParseProvisionTypes(t *testing.T) {
	devices := []string{"00008030-001A2B3C4D5E802E", "00008030-001A2B3C4D5E802E", "bad id", "A1B2C3D4E5F6A7B8C9D0E1F2A3B4C5D6E7F8A9B0"}
	cases := []struct {
		name      string
		raw       []byte
		wantType  string
		wantCount int
	}{
		{"ad hoc", profilePlist(devices, false, false), ProvisionAdHoc, 2},
		{"development", profilePlist(devices, false, true), ProvisionDevelopment, 2},
		{"enterprise", profilePlist(nil, true, false), ProvisionEnterprise, 0},
		{"app store", profilePlist(nil, false, false), ProvisionAppStore, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseProvision(tc.raw)
			if got.Type != tc.wantType || len(got.Devices) != tc.wantCount {
				t.Fatalf("got type %q with %d devices, want %q with %d", got.Type, len(got.Devices), tc.wantType, tc.wantCount)
			}
			if got.Name != "Demo AdHoc" || got.TeamName != "Example Inc." || got.ExpiresAt != 1893553445 {
				t.Fatalf("unexpected profile: %+v", got)
			}
		})
	}
	if got := parseProvision([]byte("not a profile")); got.Present() {
		t.Fatalf("garbage parsed as %+v", got)
	}
}

func TestParseIPAProvision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.ipa")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(file)
	for name, body := range map[string][]byte{
		"Payload/Demo.app/Info.plist":               []byte(samplePlist),
		"Payload/Demo.app/embedded.mobileprovision": profilePlist([]string{"00008030-001A2B3C4D5E802E"}, false, false),
	} {
		entry, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := Parse(path, "ios")
	if err != nil {
		t.Fatal(err)
	}
	if info.Provision.Type != ProvisionAdHoc || !slices.Equal(info.Provision.Devices, []string{"00008030-001A2B3C4D5E802E"}) {
		t.Fatalf("provision = %+v", info.Provision)
	}
}
