package selftls

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureCreatesAndReuses(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath, fp, err := Ensure(dir)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if certPath == "" || keyPath == "" || len(fp) != 64 {
		t.Fatalf("bad result: cert=%s key=%s fp=%q", certPath, keyPath, fp)
	}
	// Fingerprint is lowercase hex.
	for _, r := range fp {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			t.Fatalf("fingerprint %q is not lowercase hex", fp)
		}
	}
	if runtime.GOOS != "windows" { // Windows ACLs don't map to Unix modes
		keyInfo, err := os.Stat(keyPath)
		if err != nil {
			t.Fatalf("stat key: %v", err)
		}
		if keyInfo.Mode().Perm() != 0o600 {
			t.Fatalf("key permissions %v, want 0600", keyInfo.Mode().Perm())
		}
	}

	// Second call must reuse — a rotated cert would break pinned clients.
	_, _, fp2, err := Ensure(dir)
	if err != nil {
		t.Fatalf("Ensure again: %v", err)
	}
	if fp2 != fp {
		t.Fatalf("fingerprint changed on reuse: %s != %s", fp2, fp)
	}
}

func TestEnsureRefusesCorruptPair(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, CertFile), []byte("not a pem"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, KeyFile), []byte("not a key either"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Ensure(dir); err == nil {
		t.Fatal("Ensure succeeded on a corrupt certificate; want an error so the cert never silently rotates")
	}
}
