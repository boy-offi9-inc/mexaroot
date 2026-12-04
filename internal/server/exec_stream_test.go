package server

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/boy-offi9-inc/mexaroot/internal/auth"
	"github.com/boy-offi9-inc/mexaroot/internal/wire"
)

// readUntil collects pushed events (and responses) until deadline or an
// exec.end for the given stream arrives.
func readExecEnd(ctx context.Context, t *testing.T, conn *websocket.Conn, stream uint32) (wire.Message, []wire.Message) {
	t.Helper()
	var seen []wire.Message
	for {
		msg := readMsg(ctx, t, conn)
		if msg.Type == wire.TypeExecEnd {
			var end wire.ExecEnd
			if msg.DecodePayload(&end) == nil && end.Stream == stream {
				return msg, seen
			}
		}
		seen = append(seen, msg)
	}
}

func readMsg(ctx context.Context, t *testing.T, conn *websocket.Conn) wire.Message {
	t.Helper()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	msg, err := wire.Decode(data)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	return msg
}

func collectOutput(t *testing.T, events []wire.Message, stream uint32, fd int) string {
	t.Helper()
	var sb strings.Builder
	for _, ev := range events {
		if ev.Type != wire.TypeExecOutput {
			continue
		}
		var o wire.ExecOutput
		if ev.DecodePayload(&o) != nil || o.Stream != stream || o.FD != fd {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(o.Data)
		if err != nil {
			continue
		}
		sb.Write(data)
	}
	return sb.String()
}

func TestExecStream(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh is not available on Windows")
	}
	ctx, conn := dial(t, newTestServer(t))
	authenticate(ctx, t, conn)

	req, _ := wire.NewRequest("7", wire.TypeExecStart, wire.ExecStartRequest{
		Runtime: nativeRuntimeID,
		Argv:    []string{"sh", "-c", "echo out-line; echo err-line >&2"},
	})
	data, _ := wire.Encode(req)
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		t.Fatalf("Write: %v", err)
	}

	first := readMsg(ctx, t, conn)
	if first.Type != wire.TypeExecStart && first.ID != "7" {
		t.Fatalf("expected exec.start response, got %+v", first)
	}
	var started wire.StreamResponse
	if err := first.DecodePayload(&started); err != nil {
		t.Fatalf("DecodePayload(stream): %v", err)
	}
	if started.Stream == 0 {
		t.Fatal("stream id must be non-zero")
	}

	end, events := readExecEnd(ctx, t, conn, started.Stream)
	var done wire.ExecEnd
	if err := end.DecodePayload(&done); err != nil {
		t.Fatalf("DecodePayload(end): %v", err)
	}
	if done.ExitCode != 0 || done.Error != "" || done.Cancelled {
		t.Fatalf("unexpected end: %+v", done)
	}
	if got := collectOutput(t, events, started.Stream, 1); !strings.Contains(got, "out-line") {
		t.Fatalf("stdout missing from %d events: %q", len(events), got)
	}
	if got := collectOutput(t, events, started.Stream, 2); !strings.Contains(got, "err-line") {
		t.Fatalf("stderr missing: %q", got)
	}
}

func TestExecStreamCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep is not available on Windows")
	}
	ctx, conn := dial(t, newTestServer(t))
	authenticate(ctx, t, conn)

	req, _ := wire.NewRequest("1", wire.TypeExecStart, wire.ExecStartRequest{
		Runtime: nativeRuntimeID,
		Argv:    []string{"sleep", "30"},
	})
	data, _ := wire.Encode(req)
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	first := readMsg(ctx, t, conn)
	var started wire.StreamResponse
	if err := first.DecodePayload(&started); err != nil {
		t.Fatalf("DecodePayload: %v", err)
	}

	// Cancel on the fast lane: the command must die long before its 30 s.
	cancel, _ := wire.NewRequest("2", wire.TypeExecCancel, wire.ExecCancelRequest{Stream: started.Stream})
	cdata, _ := wire.Encode(cancel)
	if err := conn.Write(ctx, websocket.MessageText, cdata); err != nil {
		t.Fatalf("Write: %v", err)
	}

	begin := time.Now()
	endSeen, ackSeen := false, false
	var done wire.ExecEnd
	for !endSeen || !ackSeen {
		msg := readMsg(ctx, t, conn)
		if msg.ID == "2" {
			ackSeen = true // the cancel ack rides the fast lane
			continue
		}
		if msg.Type == wire.TypeExecEnd {
			if err := msg.DecodePayload(&done); err != nil {
				t.Fatalf("DecodePayload: %v", err)
			}
			endSeen = true
		}
	}
	elapsed := time.Since(begin)
	if !done.Cancelled {
		t.Fatalf("expected cancelled=true, got %+v", done)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("cancel took %v; the fast lane is blocked", elapsed)
	}
}

func TestExecStreamCancelUnknownStream(t *testing.T) {
	ctx, conn := dial(t, newTestServer(t))
	authenticate(ctx, t, conn)
	resp := call(ctx, t, conn, wire.TypeExecCancel, wire.ExecCancelRequest{Stream: 999})
	expectError(t, resp, wire.CodeNotFound)
}

func TestExecStreamValidation(t *testing.T) {
	ctx, conn := dial(t, newTestServer(t))
	authenticate(ctx, t, conn)
	resp := call(ctx, t, conn, wire.TypeExecStart, wire.ExecStartRequest{Runtime: nativeRuntimeID})
	expectError(t, resp, wire.CodeInvalidRequest)
	resp = call(ctx, t, conn, wire.TypeExecStart, wire.ExecStartRequest{Runtime: "nope", Argv: []string{"ls"}})
	expectError(t, resp, wire.CodeNotFound)
}

func TestExecStreamRequiresExecCapability(t *testing.T) {
	store, err := auth.OpenStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	device, err := store.Create("phone", []string{auth.CapFilesRead}) // no exec capability
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	url := newTestServerConfig(t, Config{Addr: "127.0.0.1:0", Token: testToken, Registry: newTestRegistry(t), Devices: store})
	ctx, conn := dial(t, url)
	resp := call(ctx, t, conn, wire.TypeHello, hello(device.Token, wire.Version))
	if resp.OK == nil || !*resp.OK {
		t.Fatalf("device handshake failed: %+v", resp.Error)
	}

	resp = call(ctx, t, conn, wire.TypeExecStart, wire.ExecStartRequest{
		Runtime: nativeRuntimeID, Argv: []string{"echo", "hi"},
	})
	expectError(t, resp, wire.CodeForbidden)
	resp = call(ctx, t, conn, wire.TypeExecCancel, wire.ExecCancelRequest{Stream: 1})
	expectError(t, resp, wire.CodeForbidden)
}
