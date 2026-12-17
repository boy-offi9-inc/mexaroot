package hostexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/executil"
	"github.com/boy-offi9-inc/mexaroot/internal/runtimes"
	"path/filepath"
)

const waitDelay = 2 * time.Second

// resolveName turns a bare command name into an absolute path before exec.
// exec.Command/CommandContext with a bare name runs LookPath eagerly, which
// reaches faccessat2 (arm64 syscall 439) and dies under Termux's seccomp
// filter with SIGSYS — fatal when the daemon itself runs on the phone. See
// internal/executil. Names containing a separator skip LookPath in the
// standard library and are safe to pass through. If the lookup fails, the
// bare name is returned so the exec fails with the usual not-found error.
func resolveName(name string) string {
	if name == "" || filepath.Base(name) != name {
		return name
	}
	if p, err := executil.Find(name); err == nil {
		return p
	}
	return name
}

type Command struct {
	Name    string
	Args    []string
	Dir     string
	Env     []string
	Timeout time.Duration
}

func Run(ctx context.Context, c Command) (runtimes.ExecResult, error) {
	if c.Name == "" {
		return runtimes.ExecResult{}, runtimes.ErrEmptyCommand
	}
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}

	// Running the client's chosen binary is the product: argv exec, no
	// shell, and the caller is already authenticated.
	cmd := exec.CommandContext(ctx, resolveName(c.Name), c.Args...) // codeql[go/command-injection] direct argv exec of the authenticated client's own request, no shell
	cmd.Dir = c.Dir
	cmd.Env = c.Env
	cmd.WaitDelay = waitDelay

	var stdout = newCappedBuffer(MaxExecOutput)
	var stderr = newCappedBuffer(MaxExecOutput)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	result := runtimes.ExecResult{Stdout: stdout.buf.Bytes(), Stderr: stderr.buf.Bytes()}
	if stdout.truncated() || stderr.truncated() {
		result.Truncated = true
	}

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return result, runtimes.ErrTimeout
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("run %s: %w", c.Name, err)
	}
	return result, nil
}

// cappedSink is an io.Writer that forwards to sink until Max bytes have been
// written, then silently drops the rest (the same spirit as cappedBuffer,
// but live: the bytes reach the caller as they are produced).
type cappedSink struct {
	sink      io.Writer
	remaining int
	dropped   bool
}

func (c *cappedSink) Write(p []byte) (int, error) {
	if c.dropped {
		return len(p), nil
	}
	if len(p) > c.remaining {
		p = p[:c.remaining]
		c.dropped = true
	}
	c.remaining -= len(p)
	if _, err := c.sink.Write(p); err != nil {
		return len(p), err // never abort the command over a failing writer
	}
	return len(p), nil
}

func (c *cappedSink) truncated() bool { return c.dropped }

// RunStream is Run with live output: stdout and stderr are forwarded to the
// given writers as the command produces them (fd 1 / fd 2 semantics), each
// capped at MaxExecOutput like the buffered path. A nil writer buffers into
// the result instead, so Run is RunStream(nil, nil).
func RunStream(ctx context.Context, c Command, stdout, stderr io.Writer) (runtimes.ExecResult, error) {
	if c.Name == "" {
		return runtimes.ExecResult{}, runtimes.ErrEmptyCommand
	}
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, resolveName(c.Name), c.Args...) // codeql[go/command-injection] direct argv exec of the authenticated client's own request, no shell
	cmd.Dir = c.Dir
	cmd.Env = c.Env
	cmd.WaitDelay = waitDelay

	var result runtimes.ExecResult
	var sinkOut, sinkErr *cappedSink
	if stdout == nil {
		buf := newCappedBuffer(MaxExecOutput)
		stdout = buf
		defer func() { result.Stdout = buf.buf.Bytes() }()
	} else {
		sinkOut = &cappedSink{sink: stdout, remaining: MaxExecOutput}
		stdout = sinkOut
	}
	if stderr == nil {
		buf := newCappedBuffer(MaxExecOutput)
		stderr = buf
		defer func() { result.Stderr = buf.buf.Bytes() }()
	} else {
		sinkErr = &cappedSink{sink: stderr, remaining: MaxExecOutput}
		stderr = sinkErr
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	result.Truncated = (sinkOut != nil && sinkOut.truncated()) || (sinkErr != nil && sinkErr.truncated())

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return result, runtimes.ErrTimeout
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("run %s: %w", c.Name, err)
	}
	return result, nil
}

func MergeEnv(extra map[string]string) []string {
	env := os.Environ()
	keys := make([]string, 0, len(extra))
	for key := range extra {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		env = append(env, key+"="+extra[key])
	}
	return env
}
