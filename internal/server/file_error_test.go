package server

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/boy-offi9-inc/mexaroot/internal/auth"
	"github.com/boy-offi9-inc/mexaroot/internal/wire"
)

// A wire error must survive classification unchanged: wrapping its Error()
// string into a fresh CodeInternal used to surface "internal: internal: ..."
// on the client (caught live during end-to-end chaos testing).
func TestFileErrorPreservesWireError(t *testing.T) {
	orig := &wire.Error{Code: wire.CodeInternal, Message: "boom"}
	got := fileError("push", orig)
	var werr *wire.Error
	if !errors.As(got, &werr) {
		t.Fatalf("fileError returned %T, want *wire.Error", got)
	}
	if werr.Code != wire.CodeInternal || werr.Message != "boom" {
		t.Errorf("fileError mangled the error: %q / %q", werr.Code, werr.Message)
	}
	if got.Error() != "internal: boom" {
		t.Errorf("got %q, want a single internal prefix", got.Error())
	}

	notFound := fileError("push", os.ErrNotExist)
	var nf *wire.Error
	if !errors.As(notFound, &nf) || nf.Code != wire.CodeNotFound {
		t.Errorf("os.ErrNotExist must map to not_found, got %v", notFound)
	}
}

// The hello must advertise the finer files.write grant so MCP clients can
// hide push from read-only devices.
func TestEffectiveCapabilitiesAdvertisesFilesWrite(t *testing.T) {
	srv := &Server{capabilities: []string{
		wire.CapabilityExec, wire.CapabilitySession, wire.CapabilityFile,
		wire.CapabilityForward, wire.CapabilityKeepalive,
	}}

	readOnly := &connection{server: srv, deviceCaps: []string{auth.CapFilesRead}}
	if got := readOnly.effectiveCapabilities(); slices.Contains(got, "files.write") {
		t.Errorf("read-only device advertised files.write: %v", got)
	}

	writer := &connection{server: srv, deviceCaps: []string{auth.CapFilesRead, auth.CapFilesWrite}}
	if got := writer.effectiveCapabilities(); !slices.Contains(got, "files.write") {
		t.Errorf("writable device missing files.write: %v", got)
	}

	shared := &connection{server: srv}
	if got := shared.effectiveCapabilities(); !slices.Contains(got, "files.write") {
		t.Errorf("shared-token connection missing files.write: %v", got)
	}
}
