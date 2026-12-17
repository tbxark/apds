package udid

import (
	"crypto/rand"
	"sync"
	"time"
)

const (
	// ProfileTTL is how long a downloaded profile's challenge stays valid.
	ProfileTTL = 10 * time.Minute
	// ResultTTL is how long an unread UDID result is kept.
	ResultTTL = 5 * time.Minute
	// InstallWindow is the time the lookup page asks people to finish installing
	// the profile in; it sits inside ProfileTTL to leave slack.
	InstallWindow = ProfileTTL - 2*time.Minute
)

// Sessions exchanges a single-use profile challenge for a separate result
// token. A copy of a downloaded profile cannot be used to read the result.
type Sessions struct {
	mu      sync.Mutex
	entries map[string]entry
}

type entry struct {
	id      string // empty while awaiting the device callback
	expires time.Time
	timer   *time.Timer
}

func (s *Sessions) Begin() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) >= 4096 {
		return ""
	}
	if s.entries == nil {
		s.entries = make(map[string]entry)
	}
	return s.issue("", ProfileTTL)
}

func (s *Sessions) Complete(challenge, id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[challenge]
	if !ok || e.id != "" || id == "" || !time.Now().Before(e.expires) {
		return ""
	}
	e.timer.Stop()
	delete(s.entries, challenge)
	return s.issue(id, ResultTTL)
}

func (s *Sessions) Take(token string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[token]
	if !ok || e.id == "" || !time.Now().Before(e.expires) {
		return ""
	}
	e.timer.Stop()
	delete(s.entries, token)
	return e.id
}

func (s *Sessions) issue(id string, ttl time.Duration) string {
	token := rand.Text()
	s.entries[token] = entry{
		id:      id,
		expires: time.Now().Add(ttl),
		timer: time.AfterFunc(ttl, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(s.entries, token)
		}),
	}
	return token
}
