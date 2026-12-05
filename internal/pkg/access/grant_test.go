package access

import (
	"testing"
	"time"
)

func TestGrantScopeAndExpiry(t *testing.T) {
	now := time.Unix(100, 0)
	expires := now.Add(30 * time.Minute)
	signer := NewSigner()
	value := signer.Issue("unlock", "project-1", 3, expires)
	if got := signer.Expiry(value, "unlock", "project-1", 3, now); !got.Equal(expires) {
		t.Fatalf("expiry = %s, want %s", got, expires)
	}

	tests := []struct {
		name    string
		purpose string
		subject string
		version int64
		time    time.Time
	}{
		{"another purpose", "download", "project-1", 3, now},
		{"another project", "unlock", "project-2", 3, now},
		{"changed permissions", "unlock", "project-1", 4, now},
		{"expired", "unlock", "project-1", 3, expires},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := signer.Expiry(value, tt.purpose, tt.subject, tt.version, tt.time); !got.IsZero() {
				t.Fatalf("invalid grant has expiry %s", got)
			}
		})
	}
}
