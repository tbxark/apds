package installpage

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html/template"
	"net/url"
	"strings"
	texttemplate "text/template"
	"time"

	"rsc.io/qr"

	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
)

// Renderer builds the public install pages, password gate, and iOS manifest.
type Renderer struct {
	udid     *template.Template
	title    string
	logoURL  string
	page     *template.Template
	empty    *template.Template
	plist    *texttemplate.Template
	password *template.Template
}

func New(conf config.Distribution) *Renderer {
	return &Renderer{
		udid:     template.Must(template.New("udid").Parse(udidTemplate)),
		title:    conf.InstallPage.Title,
		logoURL:  conf.InstallPage.LogoURL,
		page:     template.Must(template.New("page").Parse(pageTemplate)),
		empty:    template.Must(template.New("empty").Parse(emptyTemplate)),
		plist:    texttemplate.Must(texttemplate.New("plist").Parse(plistTemplate)),
		password: template.Must(template.New("password").Parse(passwordTemplate)),
	}
}

type HistoryItem struct {
	Version      string
	BuildNumber  string
	Size         string
	When         string
	ReleaseNotes string
	URL          string
	Current      bool
}

type RenderOptions struct {
	// UDIDURL is the UDID tool's URL on the origin serving the page; empty
	// hides the link.
	UDIDURL     string
	Row         *ent.Build
	ProjectName string
	ShareURL    string
	ManifestURL string
	PackageURL  string
	IconURL     string
	ProjectURL  string
	History     []HistoryItem
	Lang        string // "zh" or "en"
}

type i18nCopy struct {
	LangAttr         string
	InstallBtn       string
	VersionLabel     string
	BuildLabel       string
	SizeLabel        string
	UpdatedLabel     string
	DownloadsLabel   string
	NotesTitle       string
	QRTitle          string
	QRHint           string
	HistorySummary   string
	CurrentTag       string
	ViewVersion      string
	InAppBannerTitle string
	InAppBannerDesc  string
	IOSTip           string
	UDIDLabel        string
	AndroidTip       string
	LatestLinkLabel  string
	UnlockTitle      string
	UnlockDesc       string
	UnlockError      string
	PasswordLabel    string
	UnlockBtn        string
	EmptyTitle       string
	EmptyDesc        string
}

func copyForLang(lang string) i18nCopy {
	if lang == "zh" {
		return i18nCopy{
			LangAttr:         "zh-CN",
			InstallBtn:       "立即安装",
			UDIDLabel:        "获取我的 UDID",
			VersionLabel:     "版本",
			BuildLabel:       "构建号",
			SizeLabel:        "大小",
			UpdatedLabel:     "发布时间",
			DownloadsLabel:   "下载次数",
			NotesTitle:       "更新日志",
			QRTitle:          "手机扫码安装",
			QRHint:           "使用系统相机扫描二维码打开此页面",
			HistorySummary:   "历史版本",
			CurrentTag:       "当前",
			ViewVersion:      "打开",
			InAppBannerTitle: "检测到内置浏览器",
			InAppBannerDesc:  "请点击右上角「···」选择在 Safari 或系统浏览器中打开，以正常安装应用。",
			IOSTip:           "请使用 Safari 打开并点击安装。如使用企业证书签名，首次打开请在「设置 → 通用 → VPN与设备管理」中信任开发者。",
			AndroidTip:       "点击安装将下载 APK 文件，如系统提示禁止安装未知应用，请授予浏览器安装权限。",
			LatestLinkLabel:  "查看最新版入口",
			UnlockTitle:      "验证下载密码",
			UnlockDesc:       "该项目受密码保护，请输入项目密码后查看安装页面。",
			UnlockError:      "密码不正确，请重试。",
			PasswordLabel:    "下载密码",
			UnlockBtn:        "解锁下载",
			EmptyTitle:       "暂无可安装的构建",
			EmptyDesc:        "该项目尚未发布任何可用版本，请稍后再试。",
		}
	}
	return i18nCopy{
		LangAttr:         "en",
		InstallBtn:       "Install App",
		UDIDLabel:        "Get my UDID",
		VersionLabel:     "Version",
		BuildLabel:       "Build",
		SizeLabel:        "Size",
		UpdatedLabel:     "Published",
		DownloadsLabel:   "Downloads",
		NotesTitle:       "Release Notes",
		QRTitle:          "Scan to Install",
		QRHint:           "Scan with your phone camera to open this page",
		HistorySummary:   "Version History",
		CurrentTag:       "Latest",
		ViewVersion:      "Open",
		InAppBannerTitle: "In-app browser detected",
		InAppBannerDesc:  "Tap the menu button and open this page in Safari or your default browser to install.",
		IOSTip:           "Open in Safari to install on iOS. For enterprise builds, trust the developer profile in Settings > General > VPN & Device Management.",
		AndroidTip:       "Tap Install to download the APK. Allow installing from unknown sources if prompted.",
		LatestLinkLabel:  "Open project latest page",
		UnlockTitle:      "Unlock download",
		UnlockDesc:       "Enter the project's password to open the installation page.",
		UnlockError:      "The password was incorrect. Try again.",
		PasswordLabel:    "Download password",
		UnlockBtn:        "Unlock download",
		EmptyTitle:       "No published builds yet",
		EmptyDesc:        "This project does not have an installable build yet. Check back soon.",
	}
}

type footerData struct {
	Brand          string
	LogoURL        string
	ProjectURL     string
	ShowRepository bool
}

type pageData struct {
	Title        string
	Footer       footerData
	AppTitle     string
	ProjectName  string
	BundleID     string
	Platform     string
	IsIOS        bool
	UDIDURL      string
	Version      string
	BuildNumber  string
	Size         string
	Downloads    int64
	When         string
	ReleaseNotes string
	IconURL      string
	QR           template.HTML
	Install      template.URL
	History      []HistoryItem
	HistoryCount int
	Copy         i18nCopy
}

// PublishedAt is when the build became installable. A build that predates
// ready_at falls back to the time its upload was authorized.
func PublishedAt(row *ent.Build) time.Time {
	if row.ReadyAt != 0 {
		return time.Unix(row.ReadyAt, 0).UTC()
	}
	return time.Unix(row.CreatedAt, 0).UTC()
}

func (r *Renderer) Render(opts RenderOptions) ([]byte, error) {
	row := opts.Row
	isIOS := row.Platform == build.PlatformIos
	platform := "Android"
	target := opts.PackageURL
	if isIOS {
		platform = "iOS"
		target = "itms-services://?action=download-manifest&url=" + url.QueryEscape(opts.ManifestURL)
	}
	versionLabel := row.BundleVersion
	if row.BuildNumber != "" {
		versionLabel = fmt.Sprintf("%s (%s)", row.BundleVersion, row.BuildNumber)
	}
	var buf bytes.Buffer
	err := r.page.Execute(&buf, pageData{
		Title:        row.AppTitle + " " + versionLabel + " · " + r.title,
		Footer:       footerData{Brand: r.title, LogoURL: r.logoURL, ProjectURL: opts.ProjectURL, ShowRepository: true},
		AppTitle:     row.AppTitle,
		ProjectName:  opts.ProjectName,
		BundleID:     row.BundleID,
		Platform:     platform,
		IsIOS:        isIOS,
		UDIDURL:      opts.UDIDURL,
		Version:      row.BundleVersion,
		BuildNumber:  row.BuildNumber,
		Size:         HumanSize(row.FileSize),
		Downloads:    row.DownloadCount,
		When:         PublishedAt(row).Format(time.RFC3339),
		ReleaseNotes: row.ReleaseNotes,
		IconURL:      opts.IconURL,
		QR:           template.HTML(qrSVG(opts.ShareURL)),
		// The inputs are configured HTTP(S) URLs or the itms-services URL built above.
		Install:      template.URL(target),
		History:      opts.History,
		HistoryCount: len(opts.History),
		Copy:         copyForLang(opts.Lang),
	})
	return buf.Bytes(), err
}

func (r *Renderer) EmptyProject(name, platform, bundleID, lang string) ([]byte, error) {
	var buf bytes.Buffer
	err := r.empty.Execute(&buf, struct {
		Title    string
		Footer   footerData
		Name     string
		Platform string
		BundleID string
		Copy     i18nCopy
	}{
		Title:    name + " · " + r.title,
		Footer:   footerData{Brand: r.title, LogoURL: r.logoURL, ShowRepository: true},
		Name:     name,
		Platform: platform,
		BundleID: bundleID,
		Copy:     copyForLang(lang),
	})
	return buf.Bytes(), err
}

func (r *Renderer) Password(name, platform string, failed bool, lang string) ([]byte, error) {
	var buf bytes.Buffer
	err := r.password.Execute(&buf, struct {
		Name     string
		Platform string
		Footer   footerData
		Failed   bool
		Copy     i18nCopy
	}{
		Name:     name,
		Platform: platform,
		Footer:   footerData{Brand: r.title, ShowRepository: true},
		Failed:   failed,
		Copy:     copyForLang(lang),
	})
	return buf.Bytes(), err
}

func (r *Renderer) Plist(row *ent.Build, ipaURL string) ([]byte, error) {
	var buf bytes.Buffer
	err := r.plist.Execute(&buf, map[string]string{
		"URL":     xmlEscape(ipaURL),
		"Title":   xmlEscape(row.AppTitle),
		"Bundle":  xmlEscape(row.BundleID),
		"Version": xmlEscape(row.BundleVersion),
	})
	return buf.Bytes(), err
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func qrSVG(content string) string {
	code, err := qr.Encode(content, qr.L)
	if err != nil {
		return ""
	}
	n := code.Size
	const margin = 4
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="Installation QR code" shape-rendering="crispEdges">`, n+2*margin, n+2*margin)
	b.WriteString(`<rect width="100%" height="100%" fill="#fff"/>`)
	b.WriteString(`<path fill="#111" d="`)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+margin, y+margin)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

// HumanSize formats a byte count for display.
func HumanSize(size int64) string {
	switch {
	case size < 1024:
		return fmt.Sprintf("%d B", size)
	case size < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	case size < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GB", float64(size)/(1024*1024*1024))
	}
}

const sharedCSS = `
:root {
  color-scheme: light dark;
  --bg: #f5f7f9;
  --surface: #ffffff;
  --surface-muted: #eff3f5;
  --border: #dfe5e9;
  --text: #182127;
  --text-muted: #586670;
  --accent: #087666;
  --accent-fg: #fff;
  --badge-bg: #e1f4ef;
  --badge-text: #096858;
  --danger-bg: #fef2f2;
  --danger-border: #fecaca;
  --danger-text: #b91c1c;
  --warn-bg: #fffbeb;
  --warn-border: #fde68a;
  --warn-text: #92400e;
  --shadow: 0 1px 2px rgba(0,0,0,.04), 0 8px 24px rgba(0,0,0,.04);
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #101316;
    --surface: #191d21;
    --surface-muted: #242a30;
    --border: #30373d;
    --text: #eff3f5;
    --text-muted: #a5b0ba;
    --accent: #63dfbf;
    --accent-fg: #092e29;
    --badge-bg: #193a35;
    --badge-text: #7de9cc;
    --danger-bg: rgba(127,29,29,.25);
    --danger-border: rgba(248,113,113,.35);
    --danger-text: #fca5a5;
    --warn-bg: rgba(120,53,15,.28);
    --warn-border: rgba(251,191,36,.35);
    --warn-text: #fcd34d;
    --shadow: 0 1px 2px rgba(0,0,0,.4), 0 12px 32px rgba(0,0,0,.35);
  }
}
* { box-sizing: border-box; }
body {
  margin: 0;
  min-height: 100dvh;
  background: var(--bg);
  color: var(--text);
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Segoe UI", system-ui, sans-serif;
  line-height: 1.5;
  -webkit-font-smoothing: antialiased;
  padding: 20px 16px 40px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
}
.shell { width: 100%; max-width: 480px; display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; overflow-wrap: anywhere; }
.card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 16px;
  padding: clamp(16px, 5vw, 24px);
  box-shadow: var(--shadow);
}
.header { display: flex; align-items: center; gap: 16px; }
.app-icon {
  width: 68px; height: 68px; border-radius: 16px;
  flex-shrink: 0; overflow: hidden;
  border: 1px solid var(--border);
  background: var(--surface-muted);
  display: grid; place-items: center;
  color: var(--text-muted);
}
.app-icon img { width: 100%; height: 100%; object-fit: cover; display: block; }
.identity { min-width: 0; flex: 1; }
h1 { margin: 0; font-size: 1.35rem; font-weight: 650; letter-spacing: -0.02em; overflow-wrap: anywhere; }
.meta-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 6px; }
.badge {
  display: inline-flex; align-items: center; gap: 5px;
  padding: 2px 9px; border-radius: 999px;
  font-size: 0.75rem; font-weight: 550;
  background: var(--badge-bg); color: var(--badge-text);
  border: 1px solid var(--border);
}
.bundle {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 0.75rem; color: var(--text-muted); overflow-wrap: anywhere;
}
.stats {
  display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px;
  margin-top: 20px; padding-top: 18px; border-top: 1px solid var(--border);
}
.stat {
  background: var(--surface-muted);
  border-radius: 10px; padding: 10px 12px;
}
.stat-label { font-size: 0.72rem; color: var(--text-muted); margin-bottom: 2px; }
.stat-value { font-size: 0.9rem; font-weight: 600; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
a.install, button.primary {
  display: flex; align-items: center; justify-content: center; gap: 8px;
  width: 100%; margin-top: 20px; padding: 13px 18px;
  border-radius: 12px; border: 0;
  background: var(--accent); color: var(--accent-fg);
  font: inherit; font-size: 0.95rem; font-weight: 600;
  text-decoration: none; cursor: pointer;
  transition: opacity .15s ease, transform .1s ease;
}
a.install:hover, button.primary:hover { opacity: .9; }
a.install:active, button.primary:active { transform: scale(0.99); }
.notes {
  margin-top: 18px; padding-top: 16px; border-top: 1px solid var(--border);
}
.section-title { font-size: 0.8rem; font-weight: 600; color: var(--text-muted); margin: 0 0 8px; text-transform: uppercase; letter-spacing: 0.04em; }
.notes-body {
  margin: 0; font-size: 0.9rem; white-space: pre-wrap; overflow-wrap: anywhere;
  background: var(--surface-muted); border-radius: 10px; padding: 12px 14px;
}
.qr-card { display: flex; align-items: center; gap: 16px; padding: 16px 20px; }
.qr-box {
  width: 96px; height: 96px; flex-shrink: 0;
  background: #fff; padding: 6px; border-radius: 10px; border: 1px solid var(--border);
}
.qr-box svg { width: 100%; height: 100%; display: block; }
@media (min-width: 800px) {
  .shell:has(.qr-card) {
    max-width: 800px;
    grid-template-columns: minmax(0, 1fr) 272px;
    align-items: start;
    gap: 20px;
  }
  .shell:has(.qr-card) > :is(.banner-warn, .history, .tip, .footer-brand) { grid-column: 1 / -1; }
  .qr-card { flex-direction: column; padding: 24px; text-align: center; }
  .qr-box { width: 204px; height: 204px; padding: 10px; }
}
.qr-text h2 { margin: 0 0 4px; font-size: 0.92rem; font-weight: 600; }
.qr-text p { margin: 0; font-size: 0.8rem; color: var(--text-muted); }
.banner-warn {
  display: none;
  background: var(--warn-bg); border: 1px solid var(--warn-border); color: var(--warn-text);
  border-radius: 12px; padding: 12px 14px; font-size: 0.85rem;
}
.banner-warn strong { display: block; margin-bottom: 2px; }
details.history { padding: 0; overflow: hidden; }
details.history summary {
  list-style: none; cursor: pointer; padding: 14px 20px;
  display: flex; align-items: center; justify-content: space-between;
  font-size: 0.9rem; font-weight: 600;
}
details.history summary::-webkit-details-marker { display: none; }
details.history summary::after { content: "▾"; color: var(--text-muted); transition: transform .15s ease; }
details.history[open] summary::after { transform: rotate(180deg); }
.history-list { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--border); }
.history-item {
  display: flex; align-items: center; justify-content: space-between; gap: 12px;
  padding: 12px 20px; border-bottom: 1px solid var(--border);
}
.history-item:last-child { border-bottom: 0; }
.history-meta { min-width: 0; }
.history-ver { font-size: 0.88rem; font-weight: 600; display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.history-sub { font-size: 0.76rem; color: var(--text-muted); margin-top: 2px; }
.history-link {
  flex-shrink: 0; font-size: 0.8rem; font-weight: 550;
  color: var(--text); text-decoration: none;
  padding: 6px 11px; border-radius: 8px;
  border: 1px solid var(--border); background: var(--surface-muted);
}
.history-link:hover { opacity: .85; }
.tip { margin: 0; font-size: 0.78rem; color: var(--text-muted); text-align: center; padding: 0 8px; }
.footer-brand {
  flex-wrap: wrap; display: flex; align-items: center; justify-content: center; gap: 10px;
  font-size: 0.76rem; color: var(--text-muted); margin-top: 4px;
}
.footer-brand img { max-width: 100%; max-height: 22px; border-radius: 4px; }
.footer-brand a { color: inherit; text-decoration: underline; text-underline-offset: 3px; }
.footer-repo { width: 100%; text-align: center; }
.footer-repo a {
  display: inline-flex; align-items: center; gap: 6px; min-height: 24px;
  text-decoration: none; border-radius: 4px;
}
.footer-repo a:hover, .footer-repo a:focus-visible { color: var(--text); }
label.field-label { display: block; font-size: 0.85rem; font-weight: 600; margin: 18px 0 8px; }
input.field-input {
  width: 100%; padding: 11px 13px; border-radius: 10px;
  border: 1px solid var(--border); background: var(--surface-muted); color: var(--text);
  font: inherit; font-size: 1rem;
}
input.field-input:focus { outline: 2px solid var(--accent); outline-offset: 1px; }
.alert-error {
  margin-top: 14px; padding: 10px 12px; border-radius: 10px;
  background: var(--danger-bg); border: 1px solid var(--danger-border); color: var(--danger-text);
  font-size: 0.85rem;
}
`

const footerTemplate = `<footer class="footer-brand">
    {{if .Footer.LogoURL}}<img src="{{.Footer.LogoURL}}" alt="">{{end}}
    <span>{{.Footer.Brand}}</span>
    {{if .Footer.ProjectURL}}<span>·</span><a href="{{.Footer.ProjectURL}}">{{.Copy.LatestLinkLabel}}</a>{{end}}
    {{if .Footer.ShowRepository}}<div class="footer-repo">
      <a href="https://github.com/tbxark/apds" target="_blank" rel="noopener noreferrer">
        <svg width="14" height="14" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82a7.6 7.6 0 0 1 4 0c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8Z" /></svg>
        tbxark/apds
      </a>
    </div>{{end}}
  </footer>`

const pageTemplate = `<!doctype html>
<html lang="{{.Copy.LangAttr}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Title}}</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<main class="shell">
  <div id="inapp-banner" class="banner-warn" role="alert">
    <strong>{{.Copy.InAppBannerTitle}}</strong>
    <span>{{.Copy.InAppBannerDesc}}</span>
  </div>

  <section class="card">
    <div class="header">
      <div class="app-icon">
        {{if .IconURL}}
          <img src="{{.IconURL}}" alt="{{.AppTitle}}">
        {{else if .IsIOS}}
          <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 20.94c1.5 0 2.75 1.06 4 1.06 3 0 6-8 6-12.22A4.91 4.91 0 0 0 17 5c-2.22 0-4 1.44-5 2-1-.56-2.78-2-5-2a4.9 4.9 0 0 0-5 4.78C2 14 5 22 8 22c1.25 0 2.5-1.06 4-1.06Z"/><path d="M10 2c1 .5 2 2 2 5"/></svg>
        {{else}}
          <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect width="14" height="20" x="5" y="2" rx="2" ry="2"/><path d="M12 18h.01"/></svg>
        {{end}}
      </div>
      <div class="identity">
        <h1>{{.AppTitle}}</h1>
        <div class="meta-row">
          <span class="badge">{{.Platform}}</span>
          <span class="bundle">{{.BundleID}}</span>
        </div>
      </div>
    </div>

    <div class="stats">
      <div class="stat">
        <div class="stat-label">{{.Copy.VersionLabel}}</div>
        <div class="stat-value">v{{.Version}}{{if .BuildNumber}} ({{.BuildNumber}}){{end}}</div>
      </div>
      <div class="stat">
        <div class="stat-label">{{.Copy.SizeLabel}}</div>
        <div class="stat-value">{{.Size}}</div>
      </div>
      <div class="stat">
        <div class="stat-label">{{.Copy.UpdatedLabel}}</div>
        <div class="stat-value"><time class="local-time" datetime="{{.When}}">{{.When}}</time></div>
      </div>
      <div class="stat">
        <div class="stat-label">{{.Copy.DownloadsLabel}}</div>
        <div class="stat-value">{{.Downloads}}</div>
      </div>
    </div>

    <a class="install" href="{{.Install}}">{{.Copy.InstallBtn}}</a>
    {{if and .IsIOS .UDIDURL}}
    <div style="text-align:center;margin-top:14px">
      <a href="{{.UDIDURL}}" style="font-size:0.88rem;color:var(--accent)">{{.Copy.UDIDLabel}}</a>
    </div>
    {{end}}

    {{if .ReleaseNotes}}
    <div class="notes">
      <p class="section-title">{{.Copy.NotesTitle}}</p>
      <p class="notes-body">{{.ReleaseNotes}}</p>
    </div>
    {{end}}
  </section>

  {{if .QR}}
  <section class="card qr-card">
    <div class="qr-box">{{.QR}}</div>
    <div class="qr-text">
      <h2>{{.Copy.QRTitle}}</h2>
      <p>{{.Copy.QRHint}}</p>
    </div>
  </section>
  {{end}}

  {{if .History}}
  <details class="card history">
    <summary>{{.Copy.HistorySummary}} ({{.HistoryCount}})</summary>
    <ul class="history-list">
      {{range .History}}
      <li class="history-item">
        <div class="history-meta">
          <div class="history-ver">
            <span>v{{.Version}}{{if .BuildNumber}} ({{.BuildNumber}}){{end}}</span>
            {{if .Current}}<span class="badge">{{$.Copy.CurrentTag}}</span>{{end}}
          </div>
          <div class="history-sub">{{.Size}} · <time class="local-time" datetime="{{.When}}">{{.When}}</time></div>
        </div>
        <a class="history-link" href="{{.URL}}">{{$.Copy.ViewVersion}}</a>
      </li>
      {{end}}
    </ul>
  </details>
  {{end}}

  <p class="tip">{{if .IsIOS}}{{.Copy.IOSTip}}{{else}}{{.Copy.AndroidTip}}{{end}}</p>

  ` + footerTemplate + `
</main>
<script>
(function(){
  if (/MicroMessenger|QQ\/|DingTalk|Weibo|AlipayClient/i.test(navigator.userAgent)) {
    var b = document.getElementById('inapp-banner');
    if (b) b.style.display = 'block';
  }
  try {
    var fmt = new Intl.DateTimeFormat(navigator.language || 'en', { dateStyle: 'medium', timeStyle: 'short' });
    document.querySelectorAll('time.local-time').forEach(function(el) {
      var d = new Date(el.getAttribute('datetime'));
      if (!isNaN(d.getTime())) el.textContent = fmt.format(d);
    });
  } catch (e) {}
})();
</script>
</body>
</html>
`

const emptyTemplate = `<!doctype html>
<html lang="{{.Copy.LangAttr}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Title}}</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<main class="shell">
  <section class="card" style="text-align:center;padding:32px 24px">
    <h1 style="margin-bottom:8px">{{.Name}}</h1>
    <div class="meta-row" style="justify-content:center;margin-bottom:18px">
      <span class="badge">{{.Platform}}</span>
      <span class="bundle">{{.BundleID}}</span>
    </div>
    <p style="font-weight:600;margin:0 0 6px">{{.Copy.EmptyTitle}}</p>
    <p style="margin:0;font-size:0.88rem;color:var(--text-muted)">{{.Copy.EmptyDesc}}</p>
  </section>
  ` + footerTemplate + `
</main>
</body>
</html>
`

const plistTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>items</key><array><dict>
<key>assets</key><array><dict>
<key>kind</key><string>software-package</string>
<key>url</key><string>{{.URL}}</string>
</dict></array>
<key>metadata</key><dict>
<key>bundle-identifier</key><string>{{.Bundle}}</string>
<key>bundle-version</key><string>{{.Version}}</string>
<key>kind</key><string>software</string>
<key>title</key><string>{{.Title}}</string>
</dict>
</dict></array>
</dict></plist>
`

const passwordTemplate = `<!doctype html>
<html lang="{{.Copy.LangAttr}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Copy.UnlockTitle}} · {{.Name}}</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<main class="shell">
  <section class="card">
    <div class="header">
      <div class="app-icon">
        <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg>
      </div>
      <div class="identity">
        <h1>{{.Name}}</h1>
        {{if .Platform}}<div class="meta-row"><span class="badge">{{.Platform}}</span></div>{{end}}
      </div>
    </div>
    <p style="margin:14px 0 0;font-size:0.88rem;color:var(--text-muted)">{{.Copy.UnlockDesc}}</p>
    {{if .Failed}}<div class="alert-error" role="alert">{{.Copy.UnlockError}}</div>{{end}}
    <form method="post">
      <label class="field-label" for="password">{{.Copy.PasswordLabel}}</label>
      <input class="field-input" id="password" name="password" type="password" autocomplete="current-password" required autofocus>
      <button class="primary" type="submit">{{.Copy.UnlockBtn}}</button>
    </form>
  </section>
  ` + footerTemplate + `
</main>
</body>
</html>`
