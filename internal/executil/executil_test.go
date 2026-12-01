package executil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeExecutable(t *testing.T, dir, name, mode string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, os.FileMode(mustParse(mode))); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustParse(mode string) uint32 {
	switch mode {
	case "0755":
		return 0o755
	case "0644":
		return 0o644
	default:
		panic("bad mode")
	}
}

func TestFindOnPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH semantics")
	}
	dir := t.TempDir()
	want := writeExecutable(t, dir, "tool-a", "0755")
	t.Setenv("PATH", dir)
	got, err := Find("tool-a")
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got != want {
		t.Fatalf("Find = %q, want %q", got, want)
	}
}

func TestFindSkipsNonExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits")
	}
	dir := t.TempDir()
	writeExecutable(t, dir, "not-exec", "0644")
	t.Setenv("PATH", dir)
	if _, err := Find("not-exec"); err == nil {
		t.Fatal("expected ErrNotFound for a non-executable file")
	}
}

func TestFindScansEveryPathEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH semantics")
	}
	first := t.TempDir()
	second := t.TempDir()
	writeExecutable(t, first, "decoy", "0644")
	want := writeExecutable(t, second, "tool-b", "0755")
	t.Setenv("PATH", first+string(os.PathListSeparator)+second)
	got, err := Find("tool-b")
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got != want {
		t.Fatalf("Find = %q, want %q", got, want)
	}
}

func TestFindDirectoryIsNotExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "a-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if _, err := Find("a-dir"); err == nil {
		t.Fatal("expected a directory not to be reported as executable")
	}
}

func TestFindMissingName(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := Find("definitely-not-here"); err == nil {
		t.Fatal("expected ErrNotFound")
	}
	if _, err := Find(""); err == nil {
		t.Fatal("expected ErrNotFound for an empty name")
	}
}

func TestFindExplicitPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH semantics")
	}
	dir := t.TempDir()
	want := writeExecutable(t, dir, "explicit", "0755")
	got, err := Find(want)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if !strings.HasSuffix(got, filepath.Base(want)) {
		t.Fatalf("Find = %q, want suffix %q", got, filepath.Base(want))
	}
}
