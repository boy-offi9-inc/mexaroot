package main

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/ui"
)

// syncBuffer is a goroutine-safe io.Writer: deviceNotifier prints from its
// own goroutine, so tests must not read the builder concurrently.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func collectNotifier(t *testing.T, events [][3]string, wait time.Duration, done func(string) bool) string {
	t.Helper()
	var buf syncBuffer
	notify := deviceNotifier(&buf, ui.NewStyler(false), false)
	for _, e := range events {
		notify(e[0], e[1], e[2])
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if done(buf.String()) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	return buf.String()
}

func allSeen(seeks ...string) func(string) bool {
	return func(out string) bool {
		for _, s := range seeks {
			if !strings.Contains(out, s) {
				return false
			}
		}
		return true
	}
}

func TestDeviceNotifierEvents(t *testing.T) {
	out := collectNotifier(t, [][3]string{
		{"connected", "phone", "100.94.205.121"},
		{"disconnected", "phone", "100.94.205.121"},
	}, 500*time.Millisecond, allSeen(
		"phone connected from 100.94.205.121",
		"phone disconnected",
	))
	if !strings.Contains(out, "phone connected from 100.94.205.121") {
		t.Fatalf("missing connected notice: %q", out)
	}
	if !strings.Contains(out, "phone disconnected") {
		t.Fatalf("missing disconnected notice: %q", out)
	}
}

func TestDeviceNotifierCollapsesRepeats(t *testing.T) {
	var buf syncBuffer
	notify := deviceNotifier(&buf, ui.NewStyler(false), false)
	for i := 0; i < 5; i++ {
		notify("auth_failed", "", "203.0.113.9")
	}
	notify("connected", "phone", "100.94.205.121") // different event ends the run
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), "suppressed") && strings.Contains(buf.String(), "phone connected") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	out := buf.String()
	if !strings.Contains(out, "rejected a handshake from 203.0.113.9") {
		t.Fatalf("missing auth_failed notice: %q", out)
	}
	if !strings.Contains(out, "identical events suppressed") {
		t.Fatalf("missing suppressed summary: %q", out)
	}
	if !strings.Contains(out, "phone connected") {
		t.Fatalf("missing the event that ended the run: %q", out)
	}
}

func TestDeviceNotifierNeverBlocks(t *testing.T) {
	var buf syncBuffer
	notify := deviceNotifier(&buf, ui.NewStyler(false), false)
	// Flood far past the queue buffer; every call must return immediately.
	done := make(chan struct{})
	go func() {
		for i := 0; i < 10000; i++ {
			notify("auth_failed", "", "198.51.100.1")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deviceNotifier blocked under flood; the hook must never stall a connection")
	}
}
