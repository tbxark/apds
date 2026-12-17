package apppackage

import (
	"archive/zip"
	"bytes"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"howett.net/plist"
)

const (
	maxProvisionBytes   = 1 << 20
	maxProvisionDevices = 10000
	maxProvisionText    = 256
)

// Provision types reported in Provision.Type.
const (
	ProvisionAdHoc       = "ad-hoc"
	ProvisionDevelopment = "development"
	ProvisionEnterprise  = "enterprise"
	ProvisionAppStore    = "app-store"
)

var deviceID = regexp.MustCompile(`^[0-9A-Za-z-]{8,64}$`)

// Provision is the signing information read from an ipa's embedded.mobileprovision.
// The zero value means the package carries no readable profile.
type Provision struct {
	Name      string   `json:"name,omitempty"`
	Type      string   `json:"type,omitempty"`
	TeamName  string   `json:"team_name,omitempty"`
	ExpiresAt int64    `json:"expires_at,omitempty"`
	Devices   []string `json:"devices,omitempty"`
}

// Present reports whether a profile was read.
func (p Provision) Present() bool { return p.Type != "" }

func readProvision(files []*zip.File, appDir string) Provision {
	for _, file := range files {
		if file.Name != appDir+"embedded.mobileprovision" {
			continue
		}
		raw, err := readEntry(file, maxProvisionBytes)
		if err != nil {
			return Provision{}
		}
		return parseProvision(raw)
	}
	return Provision{}
}

// parseProvision extracts the plist payload from a CMS-signed mobileprovision.
// The signature is not verified: the profile is informational only.
func parseProvision(raw []byte) Provision {
	start := bytes.Index(raw, []byte("<?xml"))
	end := bytes.LastIndex(raw, []byte("</plist>"))
	if start < 0 || end < start {
		return Provision{}
	}
	var doc struct {
		Name                 string    `plist:"Name"`
		TeamName             string    `plist:"TeamName"`
		ExpirationDate       time.Time `plist:"ExpirationDate"`
		ProvisionedDevices   []string  `plist:"ProvisionedDevices"`
		ProvisionsAllDevices bool      `plist:"ProvisionsAllDevices"`
		Entitlements         struct {
			GetTaskAllow bool `plist:"get-task-allow"`
		} `plist:"Entitlements"`
	}
	if _, err := plist.Unmarshal(raw[start:end+len("</plist>")], &doc); err != nil {
		return Provision{}
	}
	out := Provision{
		Name:     cleanText(doc.Name),
		TeamName: cleanText(doc.TeamName),
	}
	if !doc.ExpirationDate.IsZero() {
		out.ExpiresAt = doc.ExpirationDate.Unix()
	}
	seen := make(map[string]struct{}, len(doc.ProvisionedDevices))
	for _, id := range doc.ProvisionedDevices {
		id = strings.TrimSpace(id)
		if !deviceID.MatchString(id) {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out.Devices = append(out.Devices, id)
		if len(out.Devices) == maxProvisionDevices {
			break
		}
	}
	switch {
	case doc.ProvisionsAllDevices:
		out.Type = ProvisionEnterprise
	case len(doc.ProvisionedDevices) > 0 && doc.Entitlements.GetTaskAllow:
		out.Type = ProvisionDevelopment
	case len(doc.ProvisionedDevices) > 0:
		out.Type = ProvisionAdHoc
	default:
		out.Type = ProvisionAppStore
	}
	return out
}

func cleanText(value string) string {
	value = strings.TrimSpace(value)
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	if utf8.RuneCountInString(value) > maxProvisionText {
		return string([]rune(value)[:maxProvisionText])
	}
	return value
}
