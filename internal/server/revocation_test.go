package server

import (
	"net"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boy-offi9-inc/mexaroot/internal/auth"
	"github.com/boy-offi9-inc/mexaroot/internal/wire"
)

// Regression (chaos round 2, 2026-12-13): devices revoke only refused FUTURE
// connections — an already-authenticated device kept relaying an open forward
// tunnel indefinitely after revocation.
func TestRevokedDeviceConnectionIsTornDown(t *testing.T) {
	echo := startEcho(t)
	host, portStr, _ := net.SplitHostPort(echo)
	port := atoi(portStr)

	store, err := auth.OpenStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	dev, err := store.Create("victim", []string{"forward"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	srv, err := New(Config{
		Addr:     "127.0.0.1:0",
		Token:    testToken,
		Version:  "test",
		Registry: newTestRegistry(t),
		Devices:  store,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	ctx, conn := dial(t, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws")
	resp := call(ctx, t, conn, wire.TypeHello, hello(dev.Token, wire.Version))
	if resp.OK == nil || !*resp.OK {
		t.Fatalf("device handshake failed: %+v", resp.Error)
	}

	// tunnel works pre-revoke
	resp = forwardOpen(ctx, t, conn, host, port)
	if resp.OK == nil || !*resp.OK {
		t.Fatalf("forward.open pre-revoke: %+v", resp.Error)
	}

	if err := store.Revoke("victim"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}

	// the watcher must close the connection within a few intervals
	expectClosed(ctx, t, conn)

	// a fresh connection with the revoked token must be refused too
	_, conn2 := dial(t, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws")
	resp2 := call(ctx, t, conn2, wire.TypeHello, hello(dev.Token, wire.Version))
	if resp2.Error == nil {
		t.Fatal("revoked token still authenticates a new connection")
	}
}
