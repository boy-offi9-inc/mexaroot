package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPairURLFromEndpoint(t *testing.T) {
	got := pairURLFromEndpoint("https://10.0.0.9:8750/pair", true)
	if got != "wss://10.0.0.9:8750/ws" {
		t.Fatalf("tls endpoint: got %q", got)
	}
	got = pairURLFromEndpoint("http://10.0.0.9:8750/pair", false)
	if got != "ws://10.0.0.9:8750/ws" {
		t.Fatalf("plain: got %q", got)
	}
	// Custom path (daemon on a subpath) is preserved.
	if u := pairURLFromEndpoint("http://10.0.0.9:8750/sub/pair", false); u != "ws://10.0.0.9:8750/sub/ws" {
		t.Fatalf("custom path: %q", u)
	}
}

func TestLoadSavedURL(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadSavedURL("", token); got != "" {
		t.Fatalf("expected empty before save, got %q", got)
	}
	if err := os.WriteFile(urlPath(token), []byte("ws://10.0.0.9:8750/ws\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadSavedURL("", token); got != "ws://10.0.0.9:8750/ws" {
		t.Fatalf("loadSavedURL = %q", got)
	}
}
