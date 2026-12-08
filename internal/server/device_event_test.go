package server

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/auth"
	"github.com/boy-offi9-inc/mexaroot/internal/wire"
)

// deviceEvent is one captured DeviceEvent hook call.
type deviceEvent struct{ event, name, ip string }

func waitForEvent(t *testing.T, got chan deviceEvent, want string, timeout time.Duration) deviceEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev := <-got:
			if ev.event == want {
				return ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %q event; got %d events so far", want, len(got))
		}
	}
}

func TestDeviceEventHookConnectedAndDisconnected(t *testing.T) {
	store, err := auth.OpenStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	got := make(chan deviceEvent, 16)
	url := newTestServerConfig(t, Config{
		Addr:        "127.0.0.1:0",
		Token:       "",
		Version:     "test",
		Devices:     store,
		DeviceEvent: func(event, name, ip string) { got <- deviceEvent{event, name, ip} },
	})
	dev, err := store.Create("hook-device", []string{"exec"})
	if err != nil {
		t.Fatalf("Create device: %v", err)
	}
	ctx, conn := dial(t, url)
	resp := call(ctx, t, conn, wire.TypeHello, hello(dev.Token, wire.Version))
	if resp.OK == nil || !*resp.OK {
		t.Fatalf("handshake failed: %+v", resp.Error)
	}
	ev := waitForEvent(t, got, "connected", 2*time.Second)
	if ev.name != "hook-device" {
		t.Fatalf("connected event named %q, want hook-device", ev.name)
	}
	if ev.ip == "" {
		t.Fatal("connected event missing remote ip")
	}
	// Close and expect the disconnected notice.
	conn.CloseNow()
	waitForEvent(t, got, "disconnected", 2*time.Second)
}

func TestDeviceEventHookCapabilityDenied(t *testing.T) {
	store, err := auth.OpenStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	got := make(chan deviceEvent, 16)
	url := newTestServerConfig(t, Config{
		Addr:        "127.0.0.1:0",
		Token:       "",
		Version:     "test",
		Devices:     store,
		DeviceEvent: func(event, name, ip string) { got <- deviceEvent{event, name, ip} },
	})
	// Read-only device: no exec capability (empty, non-nil = read-only;
	// nil would mean legacy full access).
	dev, err := store.Create("spectator", []string{})
	if err != nil {
		t.Fatalf("Create device: %v", err)
	}
	ctx, conn := dial(t, url)
	resp := call(ctx, t, conn, wire.TypeHello, hello(dev.Token, wire.Version))
	if resp.OK == nil || !*resp.OK {
		t.Fatalf("handshake failed: %+v", resp.Error)
	}
	waitForEvent(t, got, "connected", 2*time.Second)
	// Exec is outside the spectator's scope — expect refusal + notice.
	resp = call(ctx, t, conn, wire.TypeExecRun, map[string]any{"runtime": nativeRuntimeID, "argv": []string{"true"}})
	expectError(t, resp, wire.CodeForbidden)
	ev := waitForEvent(t, got, "capability_denied", 2*time.Second)
	if ev.name != "spectator" {
		t.Fatalf("capability_denied named %q, want spectator", ev.name)
	}
}

func TestDeviceEventHookAuthFailed(t *testing.T) {
	got := make(chan deviceEvent, 16)
	url := newTestServerConfig(t, Config{
		Addr:        "127.0.0.1:0",
		Token:       testToken,
		Version:     "test",
		DeviceEvent: func(event, name, ip string) { got <- deviceEvent{event, name, ip} },
	})
	ctx, conn := dial(t, url)
	resp := call(ctx, t, conn, wire.TypeHello, hello("totally-wrong-token", wire.Version))
	if resp.OK != nil && *resp.OK {
		t.Fatal("handshake unexpectedly succeeded with a wrong token")
	}
	ev := waitForEvent(t, got, "auth_failed", 2*time.Second)
	if ev.name != "" {
		t.Fatalf("auth_failed carried a device name %q; unknown tokens have no device", ev.name)
	}
	if ev.ip == "" {
		t.Fatal("auth_failed missing remote ip")
	}
}
