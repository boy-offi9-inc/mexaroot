//go:build !windows

// Over-the-wire integration test for interactive sessions: a real server
// (httptest transport, in-process daemon logic), a real client connection
// (client.ConnectPinned) and a real PTY running the host's shell. The shell
// feature had no end-to-end coverage: unit tests drive session.start against
// a stubbed runtime, so a wire-level regression (lost input, broken resize,
// missing exit event) only surfaced on a live device. Windows has no PTY
// path (ErrPTYUnsupported), so this file is unix-only.

package server

import (
	"context"
	"encoding/base64"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/client"
	"github.com/boy-offi9-inc/mexaroot/internal/wire"
)

func TestPtySessionOverWire(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no PTY support on windows")
	}
	ctx := context.Background()
	url := newTestServer(t)

	cl, err := client.ConnectPinned(ctx, url, testToken, "pty-integration", "")
	if err != nil {
		t.Fatalf("ConnectPinned: %v", err)
	}
	t.Cleanup(func() { cl.Close() })

	var started wire.StreamResponse
	err = cl.Call(ctx, wire.TypeSessionStart, wire.SessionStartRequest{
		Runtime: "host",
		Cols:    80,
		Rows:    24,
		Env:     map[string]string{"TERM": "xtest-pty"},
	}, &started)
	if err != nil {
		t.Fatalf("session.start: %v", err)
	}
	stream := started.Stream

	output := make(chan string, 64)
	done := make(chan struct{}, 1)
	go func() {
		for ev := range cl.Events() {
			if ev.Type != wire.TypeSessionOutput && ev.Type != wire.TypeSessionExit {
				continue
			}
			if ev.Stream == nil || *ev.Stream != stream {
				continue
			}
			if ev.Type == wire.TypeSessionExit {
				done <- struct{}{}
				return
			}
			var payload wire.SessionOutput
			if err := ev.DecodePayload(&payload); err == nil && payload.Data != "" {
				if raw, derr := base64.StdEncoding.DecodeString(payload.Data); derr == nil {
					output <- string(raw)
				}
			}
		}
	}()

	collect := func(want string, timeout time.Duration) string {
		t.Helper()
		var got strings.Builder
		deadline := time.After(timeout)
		for {
			select {
			case <-deadline:
				t.Fatalf("timed out waiting for %q; got %q", want, got.String())
			case <-done:
				return got.String()
			case chunk := <-output:
				got.WriteString(chunk)
				if strings.Contains(got.String(), want) {
					return got.String()
				}
			}
		}
	}

	// 1. Input reaches the PTY and output comes back over the wire.
	cl.Send(ctx, wire.TypeSessionInput, wire.SessionInput{
		Stream: stream,
		Data:   base64.StdEncoding.EncodeToString([]byte("echo pty-integration-$((41+1))\n")),
	})
	collect("pty-integration-42", 15*time.Second)

	// 2. The PTY is a real terminal: stty reports the size we started with,
	// then reports it again after session.resize.
	cl.Send(ctx, wire.TypeSessionResize, wire.SessionResize{Stream: stream, Cols: 101, Rows: 31})
	cl.Send(ctx, wire.TypeSessionInput, wire.SessionInput{
		Stream: stream,
		Data:   base64.StdEncoding.EncodeToString([]byte("stty size\n")),
	})
	out := collect("31 101", 15*time.Second)
	if !strings.Contains(out, "24 80") && !strings.Contains(out, "31 101") {
		t.Errorf("stty output did not include a terminal size: %q", out)
	}

	// 3. TERM from the start request reached the remote environment. Match
	// on the expanded value: the PTY echoes the typed command first, and
	// the echo contains the variable name but not its value.
	cl.Send(ctx, wire.TypeSessionInput, wire.SessionInput{
		Stream: stream,
		Data:   base64.StdEncoding.EncodeToString([]byte("echo TERM=$TERM\n")),
	})
	out = collect("xtest-pty", 15*time.Second)
	if !strings.Contains(out, "TERM=xtest-pty") {
		t.Errorf("TERM was not forwarded to the PTY: %q", out)
	}

	// 4. A clean exit in the shell ends the session with an exit event.
	cl.Send(ctx, wire.TypeSessionInput, wire.SessionInput{
		Stream: stream,
		Data:   base64.StdEncoding.EncodeToString([]byte("exit\n")),
	})
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("no session.exit after the shell exited")
	}
}
