package client

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net/http"
)

// pinnedTLSConfig returns a TLS config that accepts exactly one certificate:
// the one whose SHA-256 DER fingerprint equals fingerprint. Host-name
// verification is disabled on purpose — identity comes from the fingerprint,
// which arrived out-of-band next to the pairing secret, not from any CA.
func pinnedTLSConfig(fingerprint string) *tls.Config {
	return &tls.Config{
		// Skip the default chain+name verification; VerifyConnection
		// below is the whole trust decision.
		InsecureSkipVerify: true, //nolint:gosec // pinned fingerprint replaces CA trust
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return fmt.Errorf("tls: daemon presented no certificate")
			}
			sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
			got := hex.EncodeToString(sum[:])
			if got != fingerprint {
				return fmt.Errorf("tls: daemon certificate fingerprint %s does not match the pinned %s", got, fingerprint)
			}
			return nil
		},
	}
}

// pinnedHTTPClient is the same trust decision for the plain HTTPS pairing
// request (mexaroot pair posts the secret over TLS when the offer is pinned).
func pinnedHTTPClient(fingerprint string) *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: pinnedTLSConfig(fingerprint)}}
}

// PinnedHTTPClient is pinnedHTTPClient for callers outside the package
// (the client's pair command posts its secret over the same pinned TLS).
func PinnedHTTPClient(fingerprint string) *http.Client {
	return pinnedHTTPClient(fingerprint)
}
