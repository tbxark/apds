package mount

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-sphere/sphere/log"
	"github.com/go-sphere/sphere/log/logbuffer"
	"github.com/smallstep/pkcs7"
	"github.com/tbxark/apds/internal/config"
	"github.com/tbxark/apds/internal/pkg/httpsrv"
	"github.com/tbxark/apds/internal/pkg/installpage"
	"github.com/tbxark/apds/internal/pkg/udid"
	"howett.net/plist"
)

func udidServer(base string) http.Handler {
	conf := config.Distribution{PublicBaseURL: base, InstallPage: config.InstallPageConfig{Title: "QA & Test"}}
	app := &App{conf: conf, pages: installpage.New(conf), limit: credentialRateLimit()}
	engine := httpsrv.NewServer("test", "", httpsrv.Options{})
	engine.Use(app.authenticate)
	app.mountUDID(engine.Group("/"))
	return engine.(http.Handler)
}

func signedResponse(t *testing.T, challenge, id string) []byte {
	t.Helper()
	return signWithCertificate(t, challenge, id, &x509.Certificate{
		SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), NotBefore: time.Now().Add(-time.Hour),
	})
}

func signWithCertificate(t *testing.T, challenge, id string, template *x509.Certificate) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := plist.Marshal(map[string]string{"CHALLENGE": challenge, "UDID": id}, plist.XMLFormat)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := pkcs7.NewSignedData(payload)
	if err != nil {
		t.Fatal(err)
	}
	signed.SetDigestAlgorithm(pkcs7.OIDDigestAlgorithmSHA256)
	if err := signed.AddSigner(cert, key, pkcs7.SignerInfoConfig{}); err != nil {
		t.Fatal(err)
	}
	body, err := signed.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestLegacyUDIDSignature(t *testing.T) {
	const legacy = "0123456789abcdef0123456789abcdef01234567"
	raw := signWithCertificate(t, "challenge", legacy, &x509.Certificate{
		Subject:      pkix.Name{CommonName: "Apple iPhone Device CA"},
		SerialNumber: big.NewInt(2), NotBefore: time.Unix(0, 0), NotAfter: time.Unix(1000, 0),
	})
	if challenge, id, ok := udid.Parse(raw); !ok || challenge != "challenge" || id != legacy {
		t.Fatal("valid legacy device response rejected")
	}
	raw[len(raw)-1] ^= 1
	if _, _, ok := udid.Parse(raw); ok {
		t.Fatal("invalid legacy device signature accepted")
	}
}

func TestUDIDLookup(t *testing.T) {
	logs := logbuffer.New(32)
	log.InitWithBackends(logs)
	t.Cleanup(func() { log.InitWithBackends(log.NewStdioBackend()) })
	const base = "https://apps.example.org/beta"
	server := udidServer(base + "/")
	send := func(path string, body []byte, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := http.MethodGet
		if body != nil {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Accept-Language", "zh-CN")
		resp := httptest.NewRecorder()
		server.ServeHTTP(resp, req)
		if resp.Code != status {
			t.Fatalf("%s %s status = %d, want %d", method, path, resp.Code, status)
		}
		if resp.Header().Get("Cache-Control") != "no-store" || resp.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("%s privacy headers = %v", path, resp.Header())
		}
		return resp
	}
	page := send("/udid", nil, 200).Body.String()
	if !strings.Contains(page, base+"/udid/profile.mobileconfig") || !strings.Contains(page, "未签名") || !strings.Contains(page, "<svg") {
		t.Fatal("missing profile link, unsigned notice or QR code")
	}
	download := send("/udid/profile.mobileconfig", nil, 200)
	if got := download.Header().Get("Content-Type"); got != "application/x-apple-aspen-config" {
		t.Fatalf("profile content type = %q", got)
	}
	var profile struct {
		PayloadType, PayloadUUID, PayloadOrganization string
		PayloadContent                                struct {
			Challenge, URL   string
			DeviceAttributes []string
		}
	}
	if format, err := plist.Unmarshal(download.Body.Bytes(), &profile); err != nil || format != plist.XMLFormat {
		t.Fatalf("profile format = %d, err = %v", format, err)
	}
	payload := profile.PayloadContent
	if profile.PayloadType != "Profile Service" || profile.PayloadUUID == "" || profile.PayloadOrganization != "QA & Test" ||
		payload.URL != base+"/udid/callback" || payload.Challenge == "" || !slices.Equal(payload.DeviceAttributes, []string{"UDID"}) {
		t.Fatalf("unexpected profile: %+v", profile)
	}
	const id = "00008110-001122334455AABB"
	callback := signedResponse(t, payload.Challenge, id)
	tampered := bytes.Replace(callback, []byte(id), []byte("00008110-001122334455AABC"), 1)
	send("/udid/callback", tampered, 400)
	checkRetry := func(body []byte) {
		t.Helper()
		target := send("/udid/callback", body, 301).Header().Get("Location")
		if target != base+"/udid?expired=1" {
			t.Fatalf("invalid challenge redirected to %q", target)
		}
		retry := send(strings.TrimPrefix(target, base), nil, 200).Body.String()
		if strings.Contains(retry, id) || !strings.Contains(retry, "重新下载") || !strings.Contains(retry, base+"/udid") {
			t.Fatal("expected retry instructions without the UDID")
		}
	}
	checkRetry(signedResponse(t, "unknown", id))
	send("/udid/callback", signedResponse(t, payload.Challenge, "invalid"), 400)
	send("/udid/callback", []byte("<plist/>"), 400)
	send("/udid/callback", make([]byte, 32769), 413)
	location := send("/udid/callback", callback, 301).Header().Get("Location")
	token, ok := strings.CutPrefix(location, base+"/udid/result/")
	if !ok || token == "" || token == payload.Challenge || strings.Contains(location, id) {
		t.Fatalf("unexpected redirect %q", location)
	}
	checkRetry(callback)
	path := strings.TrimPrefix(location, base)
	// Profile Service follows the redirect before Safari opens the same URL.
	for range 2 {
		landing := send(path, nil, 200).Body.String()
		if strings.Contains(landing, id) || !strings.Contains(landing, `method="post"`) || !strings.Contains(landing, "查看 UDID") {
			t.Fatal("result GET must offer a form without disclosing or consuming the UDID")
		}
	}
	result := send(path, []byte{}, 200).Body.String()
	if !strings.Contains(result, id) || !strings.Contains(result, "复制 UDID") || strings.Contains(result, "<svg") {
		t.Fatal("expected the UDID and copy action without a result QR code")
	}
	if gone := send(path, []byte{}, 410).Body.String(); strings.Contains(gone, id) || !strings.Contains(gone, base+"/udid") {
		t.Fatal("used result must offer a retry without disclosing the UDID")
	}
	entries, _ := logs.History(0, 32, log.LevelDebug)
	output := fmt.Sprint(entries)
	if !strings.Contains(output, "/udid/result/:token") || strings.Contains(output, token) || strings.Contains(output, id) || strings.Contains(output, payload.Challenge) {
		t.Fatal("expected redacted access log")
	}
}

func TestUDIDProfileRetry(t *testing.T) {
	server := udidServer("https://apps.example.org")
	type profile struct {
		PayloadIdentifier string
		PayloadContent    struct{ Challenge string }
	}
	download := func() profile {
		t.Helper()
		resp := httptest.NewRecorder()
		server.ServeHTTP(resp, httptest.NewRequest("GET", "/udid/profile.mobileconfig", nil))
		var p profile
		if _, err := plist.Unmarshal(resp.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	first, next := download(), download()
	if first.PayloadIdentifier == "" || first.PayloadIdentifier == next.PayloadIdentifier ||
		first.PayloadContent.Challenge == "" || first.PayloadContent.Challenge == next.PayloadContent.Challenge {
		t.Fatal("each download must have a distinct profile identifier and challenge")
	}
}

func TestUDIDRequiresHTTPS(t *testing.T) {
	server := udidServer("http://localhost:8899")
	page := httptest.NewRecorder()
	server.ServeHTTP(page, httptest.NewRequest("GET", "/udid", nil))
	if page.Code != 200 || !strings.Contains(page.Body.String(), "HTTPS") || strings.Contains(page.Body.String(), ".mobileconfig") {
		t.Fatal("expected HTTPS instructions without download")
	}
	resp := httptest.NewRecorder()
	server.ServeHTTP(resp, httptest.NewRequest("GET", "/udid/profile.mobileconfig", nil))
	if resp.Code != 404 {
		t.Fatalf("profile status = %d, want 404", resp.Code)
	}
}
