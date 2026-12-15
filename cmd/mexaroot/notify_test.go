package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain doubles as the fake notifier and the fake clipboard tools: when
// re-invoked by notifyDone with MEXAROOT_TEST_NOTIFY_OUT set, it records its
// arguments and exits — the cross-platform way to fake an external tool in
// tests (no shell scripts, so the same fake runs on Windows CI).
func TestMain(m *testing.M) {
	if out := os.Getenv("MEXAROOT_TEST_NOTIFY_OUT"); out != "" {
		_ = os.WriteFile(out, []byte(strings.Join(os.Args[1:], " ")), 0o644)
		os.Exit(0)
	}
	// Clipboard fakes (see clipboard_test.go): the invoking binary name
	// selects the mode, so one test binary serves both tools. The hang mode
	// backs the tool-timeout regression test.
	base := strings.TrimSuffix(filepath.Base(os.Args[0]), filepath.Ext(os.Args[0]))
	if os.Getenv("MEXAROOT_TEST_CLIP_HANG") != "" {
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	}
	if strings.HasSuffix(base, "fake-clip-set") {
		data, _ := io.ReadAll(os.Stdin)
		_ = os.WriteFile(os.Getenv("MEXAROOT_TEST_CLIP_OUT"), data, 0o644)
		os.Exit(0)
	}
	if strings.HasSuffix(base, "fake-clip-get") {
		data, _ := os.ReadFile(os.Getenv("MEXAROOT_TEST_CLIP_IN"))
		_, _ = os.Stdout.Write(data)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeNotifier returns the current test binary as a stand-in notifier and
// points its output file at dir/args.
func fakeNotifier(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEXAROOT_TEST_NOTIFY_OUT", filepath.Join(t.TempDir(), "args"))
	return exe
}

func readArgs(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(os.Getenv("MEXAROOT_TEST_NOTIFY_OUT"))
	if err != nil {
		t.Fatalf("notifier not invoked: %v", err)
	}
	return string(raw)
}

// notifyDone must invoke the notifier with a single-line title and a body
// carrying the exit code — and swallow notifier failures.
func TestNotifyDoneInvokesNotifier(t *testing.T) {
	old := notifyCommand
	notifyCommand = fakeNotifier(t)
	defer func() { notifyCommand = old }()

	notifyDone("sleep 30", time.Now().Add(-30*time.Second), 0)

	seen := readArgs(t)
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
	old := notifyCommand
	notifyCommand = fakeNotifier(t)
	defer func() { notifyCommand = old }()

	notifyDone("make", time.Now(), 2)
	seen := readArgs(t)
	if !strings.Contains(seen, "exit 2") || !strings.Contains(seen, "failed") {
		t.Errorf("failure body wrong: %q", seen)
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
