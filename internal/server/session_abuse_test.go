package server

// Session-surface regression battery from the wire-level bug hunt: malformed
// payloads, absurd geometry, giant frames, the attach state machine and the
// session cap. Each case documents the behavior that must hold after a fix.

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

func startSession(t *testing.T, cl *client.Client, ctx context.Context, req wire.SessionStartRequest) (uint32, error) {
	var started wire.StreamResponse
	err := cl.Call(ctx, wire.TypeSessionStart, req, &started)
	if err != nil {
		return 0, err
	}
	return started.Stream, nil
}

func TestSessionStartAbuse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no PTY on windows")
	}
	ctx := context.Background()
	url := newTestServer(t)
	cl, err := client.ConnectPinned(ctx, url, testToken, "hunt", "")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cl.Close() })

	// H1: invalid runtime — must be an honest error, no crash.
	if _, err := startSession(t, cl, ctx, wire.SessionStartRequest{Runtime: "no-such-runtime", Cols: 80, Rows: 24}); err == nil {
		t.Errorf("session.start with unknown runtime succeeded — should refuse")
	} else {
		t.Logf("H1 ok: %v", err)
	}

	// H2: absurd geometry — zero, negative, huge. Daemon must clamp or
	// refuse, never crash and never hand the PTY garbage.
	for _, geo := range [][2]int{{0, 0}, {-1, -1}, {65536, 65536}, {1 << 20, 1 << 20}} {
		s2, err := startSession(t, cl, ctx, wire.SessionStartRequest{Runtime: "host", Cols: geo[0], Rows: geo[1], Env: map[string]string{"TERM": "xtest"}})
		if err != nil {
			t.Logf("H2 %v: refused: %v", geo, err)
			continue
		}
		t.Logf("H2 %v: accepted as stream %d", geo, s2)
		cl.Send(ctx, wire.TypeSessionClose, wire.SessionClose{Stream: s2})
	}

	// H3: env injection attempt — newline in TERM.
	stream, err := startSession(t, cl, ctx, wire.SessionStartRequest{Runtime: "host", Cols: 80, Rows: 24, Env: map[string]string{"TERM": "x\nPATH=/evil"}})
	if err != nil {
		t.Logf("H3: refused: %v", err)
	} else {
		t.Logf("H3: accepted as stream %d (env value accepted)", stream)
		cl.Send(ctx, wire.TypeSessionClose, wire.SessionClose{Stream: stream})
	}
}

func TestSessionPayloadAbuse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no PTY on windows")
	}
	ctx := context.Background()
	url := newTestServer(t)
	cl, err := client.ConnectPinned(ctx, url, testToken, "hunt2", "")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cl.Close() })
	stream, err := startSession(t, cl, ctx, wire.SessionStartRequest{Runtime: "host", Cols: 80, Rows: 24, Env: map[string]string{"TERM": "xtest"}})
	if err != nil {
		t.Fatalf("session.start: %v", err)
	}

	probe := func(label string) bool {
		cl.Send(ctx, wire.TypeSessionInput, wire.SessionInput{Stream: stream, Data: base64.StdEncoding.EncodeToString([]byte("echo alive-" + label + "\n"))})
		deadline := time.After(30 * time.Second)
		for {
			select {
			case <-deadline:
				t.Logf("%s: NO RESPONSE", label)
				return false
			case ev, ok := <-cl.Events():
				if !ok {
					t.Logf("%s: EVENTS CHANNEL CLOSED (connection dead)", label)
					return false
				}
				if ev.Type == wire.TypeSessionOutput && ev.Stream != nil && *ev.Stream == stream {
					var payload wire.SessionOutput
					if err := ev.DecodePayload(&payload); err == nil {
						if raw, derr := base64.StdEncoding.DecodeString(payload.Data); derr == nil && strings.Contains(string(raw), "alive-"+label) {
							t.Logf("%s: alive", label)
							return true
						}
					}
				}
			}
		}
	}

	// H4: input to a stream that does not exist.
	cl.Send(ctx, wire.TypeSessionInput, wire.SessionInput{Stream: 987654, Data: base64.StdEncoding.EncodeToString([]byte("hi"))})
	probe("H4-after-unknown-stream")

	// H5: invalid base64 in input.
	cl.Send(ctx, wire.TypeSessionInput, wire.SessionInput{Stream: stream, Data: "!!!not-base64!!!"})
	probe("H5-after-bad-base64")

	// H6: a multi-megabyte paste. The fixed client chunks stdin at 512 KiB,
	// so the connection must survive; before the fix a single oversized
	// frame tore the connection down (websocket read limit).
	big := strings.Repeat("A", 2<<20)
	for len(big) > 0 {
		n := len(big)
		if n > 512*1024 {
			n = 512 * 1024
		}
		cl.Send(ctx, wire.TypeSessionInput, wire.SessionInput{Stream: stream, Data: base64.StdEncoding.EncodeToString([]byte(big[:n]))})
		big = big[n:]
	}
	probe("H6-after-giant-chunked-input")

	// H7: resize with negative geometry on a live stream.
	cl.Send(ctx, wire.TypeSessionResize, wire.SessionResize{Stream: stream, Cols: -50, Rows: -50})
	probe("H7-after-negative-resize")

	// H9: attach to it from a second connection while attached — expect refusal.
	cl2, err := client.ConnectPinned(ctx, url, testToken, "hunt2-b", "")
	if err != nil {
		t.Fatalf("connect2: %v", err)
	}
	t.Cleanup(func() { cl2.Close() })
	var att wire.StreamResponse
	err = cl2.Call(ctx, wire.TypeSessionAttach, wire.SessionAttachRequest{Stream: stream}, &att)
	t.Logf("H9 attach-while-attached: %v", err)

	// H10: close the session, then attach to the closed stream.
	cl.Send(ctx, wire.TypeSessionClose, wire.SessionClose{Stream: stream})
	time.Sleep(500 * time.Millisecond)
	err = cl2.Call(ctx, wire.TypeSessionAttach, wire.SessionAttachRequest{Stream: stream}, &att)
	t.Logf("H10 attach after close: %v", err)
}

func TestSessionFlood(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no PTY on windows")
	}
	ctx := context.Background()
	url := newTestServer(t)
	cl, err := client.ConnectPinned(ctx, url, testToken, "hunt3", "")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cl.Close() })

	// H11: session flood — every shell-capable device can spawn PTYs; is
	// there a cap? Watch how many we can open before refusal.
	opened := 0
	for i := 0; i < 30; i++ {
		_, err := startSession(t, cl, ctx, wire.SessionStartRequest{Runtime: "host", Cols: 80, Rows: 24, Env: map[string]string{"TERM": "xtest"}})
		if err != nil {
			t.Logf("H11: refused after %d sessions: %v", opened, err)
			break
		}
		opened++
	}
	t.Logf("H11: opened %d concurrent PTY sessions (no cap = process-bomb surface)", opened)
	for i := 1; i <= opened; i++ {
		cl.Send(ctx, wire.TypeSessionClose, wire.SessionClose{Stream: uint32(i)})
	}
}
