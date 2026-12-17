package udid

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestSessionDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Sessions
		challenge := s.Begin()
		time.Sleep(10 * time.Minute)
		if s.Complete(challenge, "device") != "" {
			t.Fatal("expired challenge accepted")
		}
		token := s.Complete(s.Begin(), "device")
		if token == "" {
			t.Fatal("missing result token")
		}
		time.Sleep(5 * time.Minute)
		if s.Take(token) != "" {
			t.Fatal("expired result disclosed")
		}
	})
}

func TestSessionSingleUse(t *testing.T) {
	var s Sessions
	challenge := s.Begin()
	if s.Take(challenge) != "" {
		t.Fatal("challenge acted as a result token")
	}
	results := make(chan string, 2)
	for range 2 {
		go func() { results <- s.Complete(challenge, "device") }()
	}
	first, second := <-results, <-results
	if (first == "") == (second == "") {
		t.Fatal("exactly one callback must succeed")
	}
	token := first + second
	if token == challenge || s.Complete(token, "other") != "" {
		t.Fatal("challenge and result tokens must be independent")
	}
	for range 2 {
		go func() { results <- s.Take(token) }()
	}
	if got := <-results + <-results; got != "device" {
		t.Fatalf("concurrent reads returned %q, want exactly one device", got)
	}
}
