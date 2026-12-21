package mount

import "testing"

func TestRateLimitKeyGroupsAnIPv6Slash64(t *testing.T) {
	for _, tc := range []struct{ ip, want string }{
		{"203.0.113.7", "203.0.113.7"},
		{"::ffff:203.0.113.7", "203.0.113.7"},
		{"2001:db8:1:2:aaaa::1", "2001:db8:1:2::/64"},
		{"2001:db8:1:2:ffff:ffff:ffff:ffff", "2001:db8:1:2::/64"},
		{"fe80::1%eth0", "fe80::/64"},
		{"not an ip", "not an ip"},
	} {
		if got := rateLimitKey(tc.ip); got != tc.want {
			t.Errorf("rateLimitKey(%q) = %q, want %q", tc.ip, got, tc.want)
		}
	}
}
