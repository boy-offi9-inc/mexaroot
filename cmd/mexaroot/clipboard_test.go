package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/client"
	"github.com/boy-offi9-inc/mexaroot/internal/runtimes/native"
)

var nativeRuntimeID = native.New().Info().ID

// clipboardTestExe copies the test binary under a mode name so TestMain can
// tell which fake is being invoked by argv (the same binary serves set, get
// and hang modes; see TestMain in notify_test.go). No shell scripts, so the
// fakes run on every CI OS.
func clipboardTestExe(t *testing.T, mode string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ext := filepath.Ext(exe)
	fake := filepath.Join(t.TempDir(), "mexaroot-fake-clip-"+mode+ext)
	if runtime.GOOS == "windows" {
		// CopyFileContents via ReadFile/WriteFile is fine for test binaries.
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return fake
}

func TestClipboardMissingTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no clipboard tools anywhere
	origSet, origGet := clipboardSetCommand, clipboardGetCommand
	clipboardSetCommand, clipboardGetCommand = "mexaroot-fake-clip-set", "mexaroot-fake-clip-get"
	t.Cleanup(func() { clipboardSetCommand, clipboardGetCommand = origSet, origGet })

	code, err := clipboardCommand(context.Background(), nil, []string{"copy", "host", "/tmp/x"})
	if code != 1 || err == nil {
		t.Fatalf("want (1, error), got (%d, %v)", code, err)
	}
	if !strings.Contains(err.Error(), "mexaroot-fake-clip-set") {
		t.Fatalf("error should name the missing tool: %v", err)
	}
}

func TestClipboardBadUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"copy"}, {"paste", "host"}, {"shred", "host", "/x"}} {
		code, err := clipboardCommand(context.Background(), nil, args)
		if code != 2 || err == nil {
			t.Fatalf("args %v: want (2, error), got (%d, %v)", args, code, err)
		}
	}
}

func TestClipboardPasteAndCopyRoundTrip(t *testing.T) {
	payload := []byte("clipboard-payload-42")
	setExe := clipboardTestExe(t, "set")
	getExe := clipboardTestExe(t, "get")
	inFile := filepath.Join(t.TempDir(), "in.txt")
	outFile := filepath.Join(t.TempDir(), "out.txt")
	if err := os.WriteFile(inFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEXAROOT_TEST_CLIP_IN", inFile)
	t.Setenv("MEXAROOT_TEST_CLIP_OUT", outFile)
	origSet, origGet := clipboardSetCommand, clipboardGetCommand
	clipboardSetCommand, clipboardGetCommand = setExe, getExe
	t.Cleanup(func() { clipboardSetCommand, clipboardGetCommand = origSet, origGet })

	address := startTestServer(t, "secret")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cl, err := client.Connect(ctx, address, "secret", "clip-test")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cl.Close()

	// The native runtime root is the process root; use /tmp, writable
	// everywhere the tests run.
	remote := "tmp/mexaroot-clip-test/pasted.txt"

	// paste: clipboard -> remote file
	code, err := clipboardCommand(ctx, cl, []string{"paste", nativeRuntimeID, remote})
	if code != 0 || err != nil {
		t.Fatalf("paste: (%d, %v)", code, err)
	}

	// copy: remote file -> clipboard
	code, err = clipboardCommand(ctx, cl, []string{"copy", nativeRuntimeID, remote})
	if code != 0 || err != nil {
		t.Fatalf("copy: (%d, %v)", code, err)
	}

	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("clipboard set-tool not invoked: %v", err)
	}
	if !strings.Contains(string(data), "clipboard-payload-42") {
		t.Fatalf("clipboard set-tool got %q", data)
	}
}

func TestClipboardBinaryRefused(t *testing.T) {
	setExe := clipboardTestExe(t, "set")
	outFile := filepath.Join(t.TempDir(), "out.txt")
	t.Setenv("MEXAROOT_TEST_CLIP_OUT", outFile)
	origSet := clipboardSetCommand
	clipboardSetCommand = setExe
	t.Cleanup(func() { clipboardSetCommand = origSet })

	address := startTestServer(t, "secret")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cl, err := client.Connect(ctx, address, "secret", "clip-test")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cl.Close()

	// Stage a binary file through push (root-relative remote path, like the
	// round trip) and then try to clipboard-copy it.
	src := filepath.Join(t.TempDir(), "bin.bin")
	if err := os.WriteFile(src, []byte{0x00, 0x01, 0x02}, 0o600); err != nil {
		t.Fatal(err)
	}
	remote := "tmp/mexaroot-clip-test/bin.txt"
	if err := cl.Push(ctx, nativeRuntimeID, remote, src, 0o600); err != nil {
		t.Fatalf("stage binary: %v", err)
	}
	code, err := clipboardCommand(ctx, cl, []string{"copy", nativeRuntimeID, remote})
	if err == nil || !strings.Contains(err.Error(), "not text") {
		t.Fatalf("want binary refusal, got (%d, %v)", code, err)
	}
}

func TestClipboardToolTimeout(t *testing.T) {
	// A hung clipboard tool must not hold the command hostage: the process
	// is killed at the deadline and WaitDelay abandons the pipe.
	hangExe := clipboardTestExe(t, "hang")
	t.Setenv("MEXAROOT_TEST_CLIP_HANG", "1")
	origSet := clipboardSetCommand
	clipboardSetCommand = hangExe
	t.Cleanup(func() { clipboardSetCommand = origSet })

	start := time.Now()
	err := runClipboardTool(context.Background(), clipboardSetCommand, []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("want timeout error, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Fatalf("timeout took %s; the deadline did not surface", elapsed)
	}
}
