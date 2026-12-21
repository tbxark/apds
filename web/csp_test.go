package web

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestContentSecurityPolicyAllowsOnlyTheInlineScriptsOfTheIndex(t *testing.T) {
	body := "\n  (function () { document.title = 'x' })();\n"
	index := []byte("<html><head><script>" + body + "</script>" +
		`<script type="module" crossorigin src="/assets/index.js"></script></head></html>`)
	sum := sha256.Sum256([]byte(body))
	want := "script-src 'self' 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"

	policy := ContentSecurityPolicy(index)
	if !strings.HasPrefix(policy, want+";") {
		t.Fatalf("policy = %q, want it to start with %q", policy, want)
	}
	for _, directive := range []string{"object-src 'none'", "base-uri 'self'", "form-action 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(policy, directive) {
			t.Errorf("policy = %q, missing %q", policy, directive)
		}
	}
	if got := ContentSecurityPolicy([]byte("<html></html>")); !strings.HasPrefix(got, "script-src 'self';") {
		t.Errorf("policy without inline scripts = %q", got)
	}
}
