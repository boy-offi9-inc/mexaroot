package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/boy-offi9-inc/mexaroot/internal/auth"
	"github.com/boy-offi9-inc/mexaroot/internal/client"
	"github.com/boy-offi9-inc/mexaroot/internal/runtimes"
)

// testfs is a file-root runtime confined to a temp dir, so the test works
// on runners where the native root (/) is not writable.
type testfs struct{ root string }

func (r *testfs) Info() runtimes.Info {
	return runtimes.Info{ID: "testfs", Kind: runtimes.KindTermux, Name: "Test FS", State: runtimes.StateAvailable}
}
func (r *testfs) Exec(context.Context, runtimes.ExecRequest) (runtimes.ExecResult, error) {
	return runtimes.ExecResult{}, runtimes.ErrEmptyCommand
}
func (r *testfs) Root() string { return r.root }

// Regression: concurrent pushes from separate connections lost every chunk
// except one ("size mismatch: received 0 of N bytes").
func TestConcurrentPushesAllByteExact(t *testing.T) {
	registry := runtimes.NewRegistry()
	if err := registry.Register(&testfs{root: t.TempDir()}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	store, err := auth.OpenStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	device, err := store.Create("conc", []string{"exec", "shell", "files.read", "files.write", "forward"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	url := newTestServerConfig(t, Config{Addr: "127.0.0.1:0", Token: testToken, Registry: registry, Devices: store})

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
			if err := cl.Push(context.Background(), "testfs", "conc/blob-"+string(rune('a'+i))+".bin", src, 0o600); err != nil {
				results[i] = result{name: "push", err: err}
				return
			}
			// verify byte-exact through pull
			dst := filepath.Join(t.TempDir(), "dst.bin")
			if err := cl.Pull(context.Background(), "testfs", "conc/blob-"+string(rune('a'+i))+".bin", dst); err != nil {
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
