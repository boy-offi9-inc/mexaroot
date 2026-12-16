package main

// Clipboard sync between a runtime and the phone: `mexaroot clipboard copy`
// pulls a remote text file into the Termux clipboard, `paste` pushes the
// clipboard back into a remote file. Both ride on the existing push/pull
// transfer code, so there is no wire surface change. Like --notify this is
// a Termux convenience: without the termux-api package the command prints
// one hint and fails without touching the connection.

import (
	"context"
	"fmt"
	"github.com/boy-offi9-inc/mexaroot/internal/executil"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/boy-offi9-inc/mexaroot/internal/client"
)

// clipboardSetCommand / clipboardGetCommand are the external tools invoked;
// variables so tests can swap them.
var (
	clipboardSetCommand = "termux-clipboard-set"
	clipboardGetCommand = "termux-clipboard-get"
)

// clipboardMaxBytes caps how much text moves through the clipboard. Clipboards
// are for snippets, not dumps; the transfer cap (256 MiB) would be absurd here.
const clipboardMaxBytes = 1 << 20

const clipboardHint = "mexaroot: clipboard commands need the Termux:API app and `pkg install termux-api`; skipping\n"

func clipboardCommand(ctx context.Context, c *client.Client, args []string) (int, error) {
	if len(args) == 0 || (args[0] != "copy" && args[0] != "paste") {
		return 2, fmt.Errorf("usage: mexaroot clipboard copy|paste <runtime> <path>")
	}
	verb, args := args[0], args[1:]
	if len(args) != 2 {
		return 2, fmt.Errorf("usage: mexaroot clipboard %s <runtime> <path>", verb)
	}
	runtimeID, path := args[0], args[1]

	var which string
	if verb == "copy" {
		which = clipboardSetCommand
	} else {
		which = clipboardGetCommand
	}
	// executil.Find, not exec.LookPath: LookPath reaches faccessat2 on arm64,
	// which Termux's seccomp filter kills with SIGSYS (see internal/executil).
	if _, err := executil.Find(which); err != nil {
		fmt.Fprint(os.Stderr, clipboardHint)
		return 1, fmt.Errorf("termux-api tool %s not found", which)
	}

	dir, err := os.MkdirTemp("", "mexaroot-clipboard-")
	if err != nil {
		return 1, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(dir)

	switch verb {
	case "copy":
		tmp := dir + "/clipboard.txt"
		if err := c.Pull(ctx, runtimeID, path, tmp); err != nil {
			return 1, fmt.Errorf("pull: %w", err)
		}
		data, err := os.ReadFile(tmp)
		if err != nil {
			return 1, fmt.Errorf("read pulled file: %w", err)
		}
		if len(data) > clipboardMaxBytes {
			return 1, fmt.Errorf("file is %d bytes; the clipboard caps at %d — pull to a file instead", len(data), clipboardMaxBytes)
		}
		// The Android clipboard is text. Binary (invalid UTF-8, NUL bytes)
		// would be silently corrupted somewhere between termux-api and the
		// system clipboard, so refuse it instead of lying about a copy.
		if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
			return 1, fmt.Errorf("file is not text (binary content); the clipboard only carries UTF-8 text — pull to a file instead")
		}
		if err := runClipboardTool(ctx, clipboardSetCommand, data); err != nil {
			return 1, err
		}
		fmt.Printf("copied %d bytes from %s:%s to the clipboard\n", len(data), runtimeID, path)
	case "paste":
		out, err := runClipboardToolOutput(ctx, clipboardGetCommand)
		if err != nil {
			return 1, err
		}
		if int64(len(out)) > clipboardMaxBytes {
			return 1, fmt.Errorf("clipboard holds %d bytes; the cap is %d", len(out), clipboardMaxBytes)
		}
		tmp := dir + "/clipboard.txt"
		if err := os.WriteFile(tmp, out, 0o600); err != nil {
			return 1, fmt.Errorf("write temp file: %w", err)
		}
		if err := c.Push(ctx, runtimeID, path, tmp, 0o600); err != nil {
			return 1, fmt.Errorf("push: %w", err)
		}
		fmt.Printf("pasted %d bytes from the clipboard to %s:%s\n", len(out), runtimeID, path)
	}
	return 0, nil
}

// clipboardToolTimeout bounds a clipboard tool call. A hung termux-clipboard
// tool (the Android app not answering, for instance) must never hold the
// command hostage — same policy as --notify's notifier timeout.
const clipboardToolTimeout = 10 * time.Second

func runClipboardTool(ctx context.Context, name string, input []byte) error {
	ctx, cancel := context.WithTimeout(ctx, clipboardToolTimeout)
	defer cancel()
	// Resolve through executil.Find, never the bare name: exec.CommandContext
	// looks a bare name up through exec.LookPath, which reaches faccessat2 on
	// arm64 and dies under Termux's seccomp filter (see internal/executil).
	path, err := executil.Find(name)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	cmd := exec.CommandContext(ctx, path)
	// Killing the shell leaves its children (sleep 600 in the hunt battery)
	// holding the stdout pipe open; WaitDelay forces the pipe readers to
	// give up so the deadline actually surfaces.
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = strings.NewReader(string(input))
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("%s: timed out after %s — is the Termux:API app responsive?", name, clipboardToolTimeout)
		}
		return fmt.Errorf("%s: %w (%s)", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func runClipboardToolOutput(ctx context.Context, name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, clipboardToolTimeout)
	defer cancel()
	path, err := executil.Find(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	cmd := exec.CommandContext(ctx, path)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("%s: timed out after %s — is the Termux:API app responsive?", name, clipboardToolTimeout)
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}
