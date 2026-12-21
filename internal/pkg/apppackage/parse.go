package apppackage

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shogo82148/androidbinary"
	"github.com/shogo82148/androidbinary/apk"
	"howett.net/plist"
)

const (
	maxEntries       = 100000
	maxManifestBytes = 8 << 20
	maxResourceBytes = 64 << 20
	// maxInfoPlistBytes bounds an iOS Info.plist. The plist decoder recurses
	// once per nesting level, and the binary format also takes quadratic time
	// in the depth: a plist at the 8 MiB manifest limit overflows the stack
	// (a fatal error no recover can catch) or spins for minutes. Real
	// Info.plist files are a few tens of KiB.
	maxInfoPlistBytes = 256 << 10
	// maxDirectoryBytes bounds how much of the ZIP central directory is read.
	// zip.NewReader allocates a File for every entry before maxEntries can be
	// checked, roughly 235 bytes each for a 47-byte directory record. Real
	// packages with maxEntries entries use well under this.
	maxDirectoryBytes = 24 << 20
)

var errDirectoryTooLarge = errors.New("package directory is too large")

// directoryBudget fails reads once more than left bytes have been served. It
// wraps the package only while zip.NewReader reads the central directory,
// which makes the memory that call allocates proportional to a fixed budget.
type directoryBudget struct {
	io.ReaderAt
	left int64
}

func (b *directoryBudget) ReadAt(p []byte, off int64) (int, error) {
	if b.left < 0 {
		return b.ReaderAt.ReadAt(p, off)
	}
	if int64(len(p)) > b.left {
		return 0, errDirectoryTooLarge
	}
	b.left -= int64(len(p))
	return b.ReaderAt.ReadAt(p, off)
}

var bundleID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,256}$`)

// Info is the metadata read out of an ipa or apk.
type Info struct {
	AppTitle      string
	BundleID      string
	BundleVersion string
	BuildNumber   string
	IconPNG       []byte
	// Provision is set for iOS packages that embed a provisioning profile.
	Provision Provision
}

// ParseReader reads only the ZIP directory and platform metadata entries.
func ParseReader(reader io.ReaderAt, size int64, platform string) (info Info, err error) {
	// androidbinary indexes resource string pools without bounds checks and
	// panics on a malformed table. Report that as an invalid package instead
	// of unwinding through the caller.
	defer func() {
		if r := recover(); r != nil {
			info, err = Info{}, fmt.Errorf("malformed package: %v", r)
		}
	}()
	budget := &directoryBudget{ReaderAt: reader, left: maxDirectoryBytes}
	archive, err := zip.NewReader(budget, size)
	if err != nil {
		return Info{}, fmt.Errorf("open package: %w", err)
	}
	budget.left = -1 // entries are read through the same reader; lift the cap
	if len(archive.File) > maxEntries {
		return Info{}, errors.New("package has too many entries")
	}
	switch platform {
	case "ios":
		return parseIPA(archive.File)
	case "android":
		return parseAPK(archive.File)
	default:
		return Info{}, fmt.Errorf("unknown platform %q", platform)
	}
}

func parseIPA(files []*zip.File) (Info, error) {
	var chosen *zip.File
	for _, file := range files {
		name, ok := strings.CutPrefix(file.Name, "Payload/")
		if !ok || !strings.HasSuffix(name, ".app/Info.plist") || strings.Count(name, "/") != 1 {
			continue
		}
		if chosen != nil {
			return Info{}, errors.New("ipa has multiple top-level app bundles")
		}
		chosen = file
	}
	if chosen == nil {
		return Info{}, errors.New("ipa has no Info.plist")
	}
	raw, err := readEntry(chosen, maxInfoPlistBytes)
	if err != nil {
		return Info{}, err
	}
	var doc struct {
		ID          string   `plist:"CFBundleIdentifier"`
		DisplayName string   `plist:"CFBundleDisplayName"`
		Name        string   `plist:"CFBundleName"`
		Version     string   `plist:"CFBundleShortVersionString"`
		BuildNumber string   `plist:"CFBundleVersion"`
		IconFile    string   `plist:"CFBundleIconFile"`
		IconFiles   []string `plist:"CFBundleIconFiles"`
		Icons       struct {
			PrimaryIcon struct {
				IconFiles []string `plist:"CFBundleIconFiles"`
				IconName  string   `plist:"CFBundleIconName"`
			} `plist:"CFBundlePrimaryIcon"`
		} `plist:"CFBundleIcons"`
		IconsIPad struct {
			PrimaryIcon struct {
				IconFiles []string `plist:"CFBundleIconFiles"`
				IconName  string   `plist:"CFBundleIconName"`
			} `plist:"CFBundlePrimaryIcon"`
		} `plist:"CFBundleIcons~ipad"`
	}
	if _, err := plist.Unmarshal(raw, &doc); err != nil {
		return Info{}, fmt.Errorf("parse Info.plist: %w", err)
	}
	if doc.ID == "" || doc.Version == "" {
		return Info{}, errors.New("ipa is missing bundle id or version")
	}
	title := doc.DisplayName
	if title == "" {
		title = doc.Name
	}
	if title == "" {
		title = doc.ID
	}
	var iconPrefixes []string
	iconPrefixes = append(iconPrefixes, doc.Icons.PrimaryIcon.IconFiles...)
	if doc.Icons.PrimaryIcon.IconName != "" {
		iconPrefixes = append(iconPrefixes, doc.Icons.PrimaryIcon.IconName)
	}
	iconPrefixes = append(iconPrefixes, doc.IconsIPad.PrimaryIcon.IconFiles...)
	if doc.IconsIPad.PrimaryIcon.IconName != "" {
		iconPrefixes = append(iconPrefixes, doc.IconsIPad.PrimaryIcon.IconName)
	}
	iconPrefixes = append(iconPrefixes, doc.IconFiles...)
	if doc.IconFile != "" {
		iconPrefixes = append(iconPrefixes, doc.IconFile)
	}
	appDir := strings.TrimSuffix(chosen.Name, "Info.plist")
	iconPNG := extractIPAIcon(files, appDir, iconPrefixes)
	provision := readProvision(files, appDir)
	return normalize(Info{
		AppTitle:      title,
		BundleID:      doc.ID,
		BundleVersion: doc.Version,
		BuildNumber:   doc.BuildNumber,
		IconPNG:       iconPNG,
		Provision:     provision,
	})
}

func parseAPK(files []*zip.File) (Info, error) {
	var manifest, resources *zip.File
	for _, file := range files {
		switch file.Name {
		case "AndroidManifest.xml":
			if manifest != nil {
				return Info{}, errors.New("apk has multiple AndroidManifest.xml entries")
			}
			manifest = file
		case "resources.arsc":
			if resources != nil {
				return Info{}, errors.New("apk has multiple resources.arsc entries")
			}
			resources = file
		}
	}
	if manifest == nil {
		return Info{}, errors.New("apk has no AndroidManifest.xml")
	}
	raw, err := readEntry(manifest, maxManifestBytes)
	if err != nil {
		return Info{}, err
	}
	if err := checkResourceChunks(raw); err != nil {
		return Info{}, fmt.Errorf("parse AndroidManifest.xml: %w", err)
	}
	doc, err := androidbinary.NewXMLFile(bytes.NewReader(raw))
	if err != nil {
		return Info{}, fmt.Errorf("parse AndroidManifest.xml: %w", err)
	}
	var table *androidbinary.TableFile
	if resources != nil {
		raw, err := readEntry(resources, maxResourceBytes)
		if err != nil {
			return Info{}, err
		}
		if err := checkResourceChunks(raw); err != nil {
			return Info{}, fmt.Errorf("parse resources.arsc: %w", err)
		}
		table, err = androidbinary.NewTableFile(bytes.NewReader(raw))
		if err != nil {
			return Info{}, fmt.Errorf("parse resources.arsc: %w", err)
		}
	}
	var metadata apk.Manifest
	if err := doc.Decode(&metadata, table, &androidbinary.ResTableConfig{Density: 640}); err != nil {
		return Info{}, fmt.Errorf("decode AndroidManifest.xml: %w", err)
	}
	name, nameErr := metadata.Package.String()
	version, versionErr := metadata.VersionName.String()
	if nameErr != nil || versionErr != nil || name == "" || version == "" {
		return Info{}, errors.New("apk is missing package name or version")
	}
	title, err := metadata.App.Label.String()
	if err != nil || strings.TrimSpace(title) == "" || androidbinary.IsResID(title) {
		title = name
	}
	buildNumber := ""
	if code, err := metadata.VersionCode.Int32(); err == nil && code > 0 {
		buildNumber = strconv.FormatInt(int64(code), 10)
	}
	var iconHints []string
	if iconPath, err := metadata.App.Icon.String(); err == nil && iconPath != "" && !androidbinary.IsResID(iconPath) {
		iconHints = append(iconHints, iconPath)
	}
	iconPNG := extractAPKIcon(files, iconHints)
	return normalize(Info{
		AppTitle:      title,
		BundleID:      name,
		BundleVersion: version,
		BuildNumber:   buildNumber,
		IconPNG:       iconPNG,
	})
}

func readEntry(file *zip.File, limit int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("%s exceeds the metadata size limit", file.Name)
	}
	rc, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	limited := io.LimitReader(rc, limit+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%s exceeds the metadata size limit", file.Name)
	}
	return raw, nil
}

func normalize(info Info) (Info, error) {
	info.AppTitle = strings.TrimSpace(info.AppTitle)
	info.BundleVersion = strings.TrimSpace(info.BundleVersion)
	info.BundleID = strings.TrimSpace(info.BundleID)
	info.BuildNumber = strings.TrimSpace(info.BuildNumber)
	if !bundleID.MatchString(info.BundleID) {
		return Info{}, fmt.Errorf("bundle id %q is invalid", info.BundleID)
	}
	if err := text(info.AppTitle, 256); err != nil {
		return Info{}, fmt.Errorf("app title: %w", err)
	}
	if err := text(info.BundleVersion, 64); err != nil {
		return Info{}, fmt.Errorf("version: %w", err)
	}
	if info.BuildNumber != "" {
		if err := text(info.BuildNumber, 64); err != nil {
			info.BuildNumber = ""
		}
	}
	return info, nil
}

func text(value string, maxRunes int) error {
	if value == "" {
		return errors.New("must not be empty")
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return fmt.Errorf("longer than %d characters", maxRunes)
	}
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return errors.New("contains a control character")
	}
	return nil
}
