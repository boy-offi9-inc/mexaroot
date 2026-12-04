package server

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/client"
)

func fingerprintOf(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// TestConnectPinned proves the pin is the whole trust decision: the right
// fingerprint connects over TLS, the wrong one is refused.
func TestConnectPinned(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv, err := New(Config{Addr: "127.0.0.1:0", Token: testToken, Version: "test", Registry: newTestRegistry(t)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewTLSServer(srv.Handler())
	defer ts.Close()
	url := "wss" + strings.TrimPrefix(ts.URL, "https") + "/ws"
	fp := fingerprintOf(ts.Certificate())

	if _, err := client.ConnectPinned(ctx, url, testToken, "pin-test", fp); err != nil {
		t.Fatalf("ConnectPinned with correct fingerprint: %v", err)
	}

	wrong := fp
	if wrong[0] == '0' {
		wrong = "1" + wrong[1:]
	} else {
		wrong = "0" + wrong[1:]
	}
	if _, err := client.ConnectPinned(ctx, url, testToken, "pin-test", wrong); err == nil {
		t.Fatal("ConnectPinned accepted a wrong fingerprint; the pin must be the whole trust decision")
	}
}
