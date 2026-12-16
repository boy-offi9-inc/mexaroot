package main

// Finish notifications for long-running exec commands: --notify fires a
// termux-notification when the remote command completes, so a phone user can
// start a long job, lock the screen and come back when it is done. The hook
// is best-effort by design — when the Termux:API tool is missing (desktop
// use, or the app/package pair not installed) the command's own result is
// unaffected and one stderr hint explains how to enable it.

import (
	"context"
	"fmt"
	"github.com/boy-offi9-inc/mexaroot/internal/executil"
	"os"
	"os/exec"
	"strings"
	"time"
)

// notifyCommand is the external tool invoked; a variable so tests can swap it.
var notifyCommand = "termux-notification"

const notifyHint = "mexaroot: --notify needs the Termux:API app and `pkg install termux-api`; skipping\n"

// scanExecFlags strips the exec-only flags (--stream, --notify) from argv.
// Like the original --stream handling, a flag may appear anywhere before the
// "--" separator; everything after "--" (and arguments to the remote command
// in general) is passed through untouched.
func scanExecFlags(argv []string) (cmdArgv []string, stream, notify bool) {
	cmdArgv = argv[:0:0]
	for i, a := range argv {
		switch a {
		case "--":
			// Separator: everything from here on is the remote command.
			cmdArgv = append(cmdArgv, argv[i:]...)
			return cmdArgv, stream, notify
		case "--stream", "-stream":
			stream = true
		case "--notify", "-notify":
			notify = true
		default:
			cmdArgv = append(cmdArgv, a)
		}
	}
	return cmdArgv, stream, notify
}

// notifyDone posts a completion notification for a finished exec command.
// title is the command as typed; started is when the command began. Errors
// never propagate: a notification failure must not turn an exiting-zero
// command into a failing mexaroot run.
func notifyDone(title string, started time.Time, exitCode int) {
	// executil.Find, not exec.LookPath: LookPath reaches faccessat2 on arm64,
	// which Termux's seccomp filter kills with SIGSYS (see internal/executil).
	path, err := executil.Find(notifyCommand)
	if err != nil {
		fmt.Fprint(os.Stderr, notifyHint)
		return
	}
	elapsed := time.Since(started).Round(100 * time.Millisecond)
	status := fmt.Sprintf("exit %d · %s", exitCode, elapsed)
	if exitCode != 0 {
		status += " — failed"
	}
	// A hung notifier must never hold the command's exit hostage.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// termux-notification takes the body as a positional argument; keep it
	// single-line and short so the Android notification stays readable.
	body := title
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[:i]
	}
	cmd := exec.CommandContext(ctx, path, "--title", "mexaroot: "+body, "--content", status)
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "mexaroot: notification failed: %v\n", err)
	}
}
