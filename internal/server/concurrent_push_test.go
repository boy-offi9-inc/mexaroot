package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/boy-offi9-inc/mexaroot/internal/auth"
	"github.com/boy-offi9-inc/mexaroot/internal/client"
)

// Regression: concurrent pushes from separate connections lost every chunk
// except one ("size mismatch: received 0 of N bytes").
func TestConcurrentPushesAllByteExact(t *testing.T) {
	store, err := auth.OpenStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	device, err := store.Create("conc", []string{"exec", "shell", "files.read", "files.write", "forward"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	url := newTestServerConfig(t, Config{Addr: "127.0.0.1:0", Token: testToken, Registry: newTestRegistry(t), Devices: store})

	const n = 4
	type result struct {
		name string
		err  error
	}
	results := make([]result, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cl, err := client.ConnectPinned(context.Background(), url, device.Token, "conc-push", "")
			if err != nil {
				results[i] = result{err: err}
				return
			}
			defer cl.Close()
			src := filepath.Join(t.TempDir(), "src.bin")
			data := make([]byte, 300_000+i*1000)
			if _, err := rand.Read(data); err != nil {
				results[i] = result{err: err}
				return
			}
			if err := os.WriteFile(src, data, 0o600); err != nil {
				results[i] = result{err: err}
				return
			}
			sum := sha256.Sum256(data)
			_ = hex.EncodeToString(sum[:])
			if err := cl.Push(context.Background(), "host", "conc/blob-"+string(rune('a'+i))+".bin", src, 0o600); err != nil {
				results[i] = result{name: "push", err: err}
				return
			}
			// verify byte-exact through pull
			dst := filepath.Join(t.TempDir(), "dst.bin")
			if err := cl.Pull(context.Background(), "host", "conc/blob-"+string(rune('a'+i))+".bin", dst); err != nil {
				results[i] = result{name: "pull", err: err}
				return
			}
			got, err := os.ReadFile(dst)
			if err != nil {
				results[i] = result{name: "read", err: err}
				return
			}
			gsum := sha256.Sum256(got)
			if gsum != sum {
				results[i] = result{name: "hash", err: errors.New("content mismatch")}
				return
			}
		}(i)
	}
	wg.Wait()
	for i, r := range results {
		if r.err != nil {
			t.Errorf("client %d (%s): %v", i, r.name, r.err)
		}
	}
}
