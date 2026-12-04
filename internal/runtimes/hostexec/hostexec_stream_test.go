package hostexec

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/runtimes"
)

func TestRunStreamsLiveOutput(t *testing.T) {
	var out, errw bytes.Buffer
	res, err := RunStream(context.Background(), Command{
		Name: "sh",
		Args: []string{"-c", "printf out; printf err >&2; exit 4"},
	}, &out, &errw)
	if err != nil {
		t.Fatalf("RunStream: %v", err)
	}
	if out.String() != "out" || errw.String() != "err" {
		t.Fatalf("live output: stdout=%q stderr=%q", out.String(), errw.String())
	}
	if res.ExitCode != 4 {
		t.Fatalf("exit code: %d", res.ExitCode)
	}
	if res.Truncated {
		t.Fatal("nothing should be truncated here")
	}
}

func TestRunStreamCapsOutput(t *testing.T) {
	var out bytes.Buffer
	res, err := RunStream(context.Background(), Command{
		Name: "sh",
		Args: []string{"-c", "printf 'x%.0s' $(seq 1 9000000) | tr -d '\\n'"},
	}, &out, nil)
	if err != nil {
		t.Fatalf("RunStream: %v", err)
	}
	if !res.Truncated {
		t.Fatal("expected truncated=true past the cap")
	}
	if out.Len() != MaxExecOutput {
		t.Fatalf("live sink kept %d bytes, want the %d cap", out.Len(), MaxExecOutput)
	}
}

func TestRunStreamCancelKillsProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := RunStream(ctx, Command{Name: "sleep", Args: []string{"30"}}, nil, nil)
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
		// Killed: RunStream reports the kill as a -1 exit via the
		// ExitError path (nil error), matching Run's semantics. The
		// assertion is that the process died promptly.
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not kill the process")
	}
}

func TestRunStreamEmptyName(t *testing.T) {
	if _, err := RunStream(context.Background(), Command{}, nil, nil); !errors.Is(err, runtimes.ErrEmptyCommand) {
		t.Fatalf("expected ErrEmptyCommand, got %v", err)
	}
}
