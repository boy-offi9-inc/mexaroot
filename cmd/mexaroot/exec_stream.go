package main

// Streaming exec for the CLI: mexaroot exec --stream <runtime> [--] cmd…
// prints output as the daemon produces it instead of waiting for exit, and
// Ctrl-C cancels the remote command instead of just dropping the connection.

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/client"
	"github.com/boy-offi9-inc/mexaroot/internal/wire"
)

const cancelGrace = 5 * time.Second

// execStreamCommand runs argv in target over exec.start/exec.output/exec.end
// and returns the command's exit code. notify posts a termux-notification
// when the stream ends, cancelled or not.
func execStreamCommand(ctx context.Context, c *client.Client, target string, argv []string, jsonMode bool, notify bool) (int, error) {
	if jsonMode {
		return 2, errors.New("--json is not supported with --stream; plain exec -j gives the buffered JSON")
	}
	started := time.Now()
	stream, err := c.ExecStream(ctx, wire.ExecStartRequest{Runtime: target, Argv: argv})
	if err != nil {
		return 1, fmt.Errorf("exec: %w", err)
	}

	for {
		select {
		case <-ctx.Done():
			// Ctrl-C: cancel on the daemon's fast lane (fire and forget),
			// then wait for the confirming exec.end.
			bgCtx, stop := context.WithTimeout(context.Background(), cancelGrace)
			_ = c.ExecCancel(bgCtx, stream)
			_ = stop
			code := drainExecEnd(c, stream, cancelGrace)
			if notify {
				notifyDone(strings.Join(argv, " ")+" (cancelled)", started, code)
			}
			return code, nil
		case ev, ok := <-c.Events():
			if !ok {
				return 1, client.ErrClosed
			}
			code, done, err := handleExecEvent(ev, stream, os.Stdout, os.Stderr)
			if done {
				if notify {
					notifyDone(strings.Join(argv, " "), started, code)
				}
				return code, err
			}
		}
	}
}

// drainExecEnd waits for the exec.end of a cancelled stream. The result is
// always the interrupt exit code; the wait is bounded because the daemon may
// be gone entirely.
func drainExecEnd(c *client.Client, stream uint32, timeout time.Duration) int {
	deadline := time.After(timeout)
	for {
		select {
		case <-deadline:
			return 130
		case ev, ok := <-c.Events():
			if !ok {
				return 130
			}
			if ev.Type == wire.TypeExecEnd {
				var end wire.ExecEnd
				if ev.DecodePayload(&end) == nil && end.Stream == stream {
					return 130
				}
			}
		}
	}
}

// handleExecEvent processes one event for a given stream. done=true means
// the stream ended and code/err are the final answer.
func handleExecEvent(ev wire.Message, stream uint32, out, errw *os.File) (code int, done bool, err error) {
	switch ev.Type {
	case wire.TypeExecOutput:
		var o wire.ExecOutput
		if ev.DecodePayload(&o) != nil || o.Stream != stream {
			return 0, false, nil
		}
		data, derr := base64.StdEncoding.DecodeString(o.Data)
		if derr != nil {
			return 0, false, nil
		}
		if o.FD == 2 {
			errw.Write(data)
		} else {
			out.Write(data)
		}
		return 0, false, nil
	case wire.TypeExecEnd:
		var end wire.ExecEnd
		if ev.DecodePayload(&end) != nil || end.Stream != stream {
			return 0, false, nil
		}
		if end.Error != "" {
			fmt.Fprintln(errw, "mexaroot:", end.Error)
			return 1, true, nil
		}
		if end.Truncated {
			fmt.Fprintln(errw, "mexaroot: output exceeded the 8 MiB exec cap and was cut off")
		}
		return end.ExitCode, true, nil
	}
	return 0, false, nil
}
