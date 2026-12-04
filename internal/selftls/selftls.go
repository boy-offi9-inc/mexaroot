// Package selftls gives the daemon a persistent self-signed certificate so
// client and daemon can run a TLS tunnel with a pinned fingerprint instead
// of relying on an SSH tunnel or a public CA.
//
// The threat model is the pairing flow: the daemon prints its certificate's
// SHA-256 fingerprint in the pair offer (QR + URI), the client pins that
// fingerprint when it connects. The certificate is not meant to be trusted
// because a CA vouches for it — nobody does — but because its hash arrived
// out-of-band, next to the pairing secret. Replaces the SSH tunnel for
// loopback-to-LAN and direct Wi-Fi setups.
package selftls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

const (
	CertFile = "tls-cert.pem"
	KeyFile  = "tls-key.pem"
)

// Fingerprint is the lowercase hex SHA-256 of the certificate's DER form
// (what `openssl x509 -fingerprint -sha256` prints, without colons).
func Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// Load reads an existing certificate pair and returns its fingerprint.
func Load(certPath, keyPath string) (string, error) {
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return "", err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return "", err
	}
	return Fingerprint(leaf), nil
}

// Ensure returns usable cert/key paths and the certificate's fingerprint,
// creating a fresh self-signed pair in dir on first use and reusing the
// existing one afterwards (a rotated cert would break every pinned client).
func Ensure(dir string) (certPath, keyPath, fingerprint string, err error) {
	certPath = filepath.Join(dir, CertFile)
	keyPath = filepath.Join(dir, KeyFile)
	if fp, err := Load(certPath, keyPath); err == nil {
		return certPath, keyPath, fp, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		// A corrupt or unreadable pair is a real problem: refuse rather
		// than silently rotating the cert every pinned client trusts.
		return "", "", "", fmt.Errorf("load existing TLS certificate: %w", err)
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", fmt.Errorf("generate key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", "", fmt.Errorf("generate serial: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "mexarootd"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0), // re-issue by deleting the files
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		// Loopback names plus a LAN name: the client does not verify the
		// name chain (it pins the fingerprint), but a matching name keeps
		// ordinary TLS tooling usable too.
		DNSNames: []string{"localhost", "mexaroot"},
		IPAddresses: []net.IP{
			net.IPv4(127, 0, 0, 1), net.IPv6loopback,
			net.IPv4(192, 168, 0, 1), net.IPv4(10, 0, 0, 1),
		},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", "", "", fmt.Errorf("create certificate: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", "", err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	// Write via temp files so a half-written cert never replaces a good one.
	if err := writeAtomic(certPath, certPEM, 0o644); err != nil {
		return "", "", "", err
	}
	if err := writeAtomic(keyPath, keyPEM, 0o600); err != nil {
		return "", "", "", err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return "", "", "", err
	}
	return certPath, keyPath, Fingerprint(leaf), nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
