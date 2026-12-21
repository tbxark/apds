package web

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strings"
)

// inlineScript matches a script element without attributes, which is how the
// console's index.html sets the color scheme before the bundle loads.
var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// ContentSecurityPolicy is the policy for the console page. Scripts may come
// only from the console's own origin or be one of the inline scripts in index,
// allowed by hash; the page cannot be framed, and plugins and <base> tricks are
// off. Images, styles and requests are left open: the console shows icons and
// uploads to the configured public URL, which may be another origin.
func ContentSecurityPolicy(index []byte) string {
	scripts := []string{"'self'"}
	for _, match := range inlineScript.FindAllSubmatch(index, -1) {
		sum := sha256.Sum256(match[1])
		scripts = append(scripts, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return strings.Join([]string{
		"script-src " + strings.Join(scripts, " "),
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}
