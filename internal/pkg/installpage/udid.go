package installpage

import (
	"bytes"
	"html/template"

	"github.com/tbxark/apds/internal/pkg/udid"
)

type UDIDView struct {
	ID      string
	Handoff bool
	Expired bool
}

// UDID renders the UDID tool page; udidURL is the tool's URL on the origin
// serving it, or empty when that origin is not HTTPS.
func (r *Renderer) UDID(lang, udidURL string, view UDIDView) ([]byte, error) {
	var qr template.HTML
	if udidURL != "" && view == (UDIDView{}) {
		qr = template.HTML(qrSVG(udidURL))
	}
	var buf bytes.Buffer
	err := r.udid.Execute(&buf, struct {
		Copy   i18nCopy
		ZH     bool
		Footer footerData
		URL    string
		UDIDView
		QR             template.HTML
		InstallMinutes int
		KeepMinutes    int
	}{
		InstallMinutes: int(udid.InstallWindow.Minutes()), KeepMinutes: int(udid.ResultTTL.Minutes()),
		Copy: copyForLang(lang), ZH: lang == "zh",
		Footer: footerData{Brand: r.title},
		URL:    udidURL, UDIDView: view, QR: qr,
	})
	return buf.Bytes(), err
}

const udidTemplate = `<!doctype html>
<html lang="{{.Copy.LangAttr}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>{{.Copy.UDIDLabel}} · {{.Footer.Brand}}</title>
<style>` + sharedCSS + `
.intro { color: var(--text-muted); margin: 10px 0 0; font-size: 0.9rem; }
.steps { list-style: none; padding: 0; margin: 20px 0; counter-reset: step; font-size: 0.9rem; }
.steps li { display: flex; align-items: baseline; gap: 10px; margin-top: 12px; }
.steps li::before {
  counter-increment: step; content: counter(step); text-align: center;
  flex: none; width: 24px; line-height: 24px; font-size: 0.8rem; font-weight: 650;
  background: var(--badge-bg); color: var(--badge-text); border-radius: 50%;
}
.notice { background: var(--warn-bg); color: var(--warn-text); border-radius: 10px; padding: 12px; font-size: 0.82rem; }
#udid { display: block; margin: 18px 0; font-size: 1rem; -webkit-user-select: all; user-select: all; }
@media (max-width: 799px) { .qr-card { display: none; } }
</style>
</head>
<body>
<main class="shell">
  <section class="card">
    {{if .ID}}
    <h1>{{if .ZH}}本机 UDID{{else}}Your device UDID{{end}}</h1>
    <code class="notes-body" id="udid">{{.ID}}</code>
    <p class="intro">{{if .ZH}}结果仅显示一次，请在离开前复制。只与信任的开发者分享。{{else}}Copy this before leaving. The link works once. Only share your UDID with a developer you trust.{{end}}</p>
    <button type="button" class="primary" id="copy" aria-live="polite">{{if .ZH}}复制 UDID{{else}}Copy UDID{{end}}</button>
    <script>
      const button = document.getElementById('copy');
      button.addEventListener('click', async () => {
        const code = document.getElementById('udid');
        try {
          await navigator.clipboard.writeText(code.textContent);
          button.textContent = {{if .ZH}}'已复制'{{else}}'Copied'{{end}};
        } catch {
          window.getSelection().selectAllChildren(code);
          button.textContent = {{if .ZH}}'请长按上方 UDID 复制'{{else}}'Touch and hold the UDID to copy'{{end}};
        }
      });
    </script>
    {{else if .Handoff}}
    <h1>{{.Copy.UDIDLabel}}</h1>
    <form method="post" id="result">
      <button type="submit" class="primary">{{if .ZH}}查看 UDID{{else}}View UDID{{end}}</button>
    </form>
    <script>
      function showResult() {
        if (document.visibilityState !== 'visible') return;
        document.removeEventListener('visibilitychange', showResult);
        document.getElementById('result').submit();
      }
      document.addEventListener('visibilitychange', showResult);
      showResult();
    </script>
    {{else if .Expired}}
    <h1>{{if .ZH}}本次查询已失效{{else}}Lookup unavailable{{end}}</h1>
    <p class="intro">{{if .ZH}}描述文件或结果链接已使用或已过期。请重新下载描述文件，并在「设置」中安装最新下载的版本。{{else}}The profile or result link has expired or was already used. Download a new profile and install the latest one in Settings.{{end}}</p>
    <a class="install" href="{{.URL}}">{{if .ZH}}重新获取 UDID{{else}}Try again{{end}}</a>
    {{else}}
    <h1>{{.Copy.UDIDLabel}}</h1>
    {{if .URL}}
    <p class="intro">{{if .ZH}}UDID 是设备的唯一标识，开发者可用它登记内测设备。{{else}}A UDID identifies your device so a developer can register it for beta testing.{{end}}</p>
    <ol class="steps">
      {{if .ZH}}
      <li>在 iPhone 的 Safari 中打开本页，轻点下方按钮并允许下载。</li>
      <li>在 {{.InstallMinutes}} 分钟内打开「设置」→「已下载描述文件」，查看详情并轻点「安装」。</li>
      <li>返回 Safari，复制本机的 UDID。</li>
      {{else}}
      <li>Open this page in Safari on your iPhone and allow the download below.</li>
      <li>Within {{.InstallMinutes}} minutes, open Settings → Profile Downloaded. Review the profile and tap Install.</li>
      <li>Return to Safari and copy your UDID.</li>
      {{end}}
    </ol>
    <div class="notice">{{if .ZH}}此描述文件未签名。仅在信任本站时安装。它只请求 UDID，服务器在首次查看后立即删除结果，未查看的结果最多保留 {{.KeepMinutes}} 分钟。{{else}}This profile is unsigned. Install it only if you trust this site. It requests only your UDID. The server deletes the result on first view or after {{.KeepMinutes}} minutes.{{end}}</div>
    <a class="install" href="{{.URL}}/profile.mobileconfig">{{if .ZH}}下载描述文件{{else}}Download profile{{end}}</a>
    {{else}}
    <p class="intro">{{if .ZH}}获取 UDID 需要 HTTPS。请联系管理员配置站点的 HTTPS 公网地址。{{else}}UDID lookup requires HTTPS. Ask the administrator to configure an HTTPS public URL.{{end}}</p>
    {{end}}
    {{end}}
  </section>
  {{if .QR}}
  <section class="card qr-card">
    <div class="qr-box">{{.QR}}</div>
    <div class="qr-text">
      <h2>{{if .ZH}}在 iPhone 上打开{{else}}Open on iPhone{{end}}</h2>
      <p>{{if .ZH}}用相机扫码，在 Safari 中继续{{else}}Scan with Camera to continue in Safari{{end}}</p>
    </div>
  </section>
  {{end}}
  ` + footerTemplate + `
</main>
</body>
</html>`
