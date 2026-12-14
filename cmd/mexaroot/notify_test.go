package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// notifyDone must invoke the notifier with a single-line title and a body
// carrying the exit code and duration — and swallow notifier failures.
func TestNotifyDoneInvokesNotifier(t *testing.T) {
	dir := t.TempDir()
	seen := ""
	fake := filepath.Join(dir, "fake-notify")
	script := "#!/bin/sh\nprintf '%s' \"$*\" > " + filepath.Join(dir, "args") + "\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// Point LookPath at the fake by testing through a renamed variable.
	old := notifyCommand
	notifyCommand = fake
	defer func() { notifyCommand = old }()

	notifyDone("sleep 30", time.Now().Add(-30*time.Second), 0)

	raw, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatalf("notifier not invoked: %v", err)
	}
	seen = string(raw)
	if !strings.Contains(seen, "--title") || !strings.Contains(seen, "mexaroot: sleep 30") {
		t.Errorf("title missing: %q", seen)
	}
	if !strings.Contains(seen, "exit 0") {
		t.Errorf("exit code missing from body: %q", seen)
	}
	if strings.Contains(seen, "\n") {
		t.Errorf("title must be single-line: %q", seen)
	}
}

func TestNotifyDoneBodyMarksFailure(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fake-notify")
	script := "#!/bin/sh\nprintf '%s' \"$*\" > " + filepath.Join(dir, "args") + "\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := notifyCommand
	notifyCommand = fake
	defer func() { notifyCommand = old }()

	notifyDone("make", time.Now(), 2)
	raw, _ := os.ReadFile(filepath.Join(dir, "args"))
	if !strings.Contains(string(raw), "exit 2") || !strings.Contains(string(raw), "failed") {
		t.Errorf("failure body wrong: %q", raw)
	}
}

func TestNotifyDoneMissingToolIsSilent(t *testing.T) {
	old := notifyCommand
	notifyCommand = "mexaroot-definitely-not-installed-tool"
	defer func() { notifyCommand = old }()
	// Must not panic and must not take down the process; hint goes to stderr.
	notifyDone("echo hi", time.Now(), 0)
}

func TestScanExecFlags(t *testing.T) {
	cases := []struct {
		name       string
		in         []string
		wantArgv   []string
		wantStream bool
		wantNotify bool
	}{
		{"plain", []string{"host", "ls"}, []string{"host", "ls"}, false, false},
		{"stream", []string{"--stream", "host", "ls"}, []string{"host", "ls"}, true, false},
		{"both", []string{"--notify", "--stream", "host", "ls"}, []string{"host", "ls"}, true, true},
		{"separator", []string{"--notify", "--", "host", "--notify"}, []string{"--", "host", "--notify"}, false, true},
		{"flag after runtime", []string{"host", "--stream", "ls"}, []string{"host", "ls"}, true, false},
		{"notify after runtime", []string{"host", "--notify", "ls"}, []string{"host", "ls"}, false, true},
		{"remote flag eaten before -- (same as --stream semantics)", []string{"host", "grep", "--notify", "x"}, []string{"host", "grep", "x"}, false, true},
	}
	for _, tc := range cases {
		argv, stream, notify := scanExecFlags(tc.in)
		if strings.Join(argv, " ") != strings.Join(tc.wantArgv, " ") || stream != tc.wantStream || notify != tc.wantNotify {
			t.Errorf("%s: scanExecFlags(%v) = %v, %v, %v; want %v, %v, %v",
				tc.name, tc.in, argv, stream, notify, tc.wantArgv, tc.wantStream, tc.wantNotify)
		}
	}
}
