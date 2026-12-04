package server

// Streaming exec: exec.start runs a command and pushes its output back as
// exec.output events (fd 1 = stdout, fd 2 = stderr), ending with exec.end.
// exec.cancel stops a running stream. The cancel message is answered inline
// by the connection read loop — never queued behind inflight execs — so
// Ctrl-C on a stuck command always works (the mosh lesson: interrupt
// priority is a correctness property, not a nicety).

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/runtimes"
	"github.com/boy-offi9-inc/mexaroot/internal/wire"
)

const maxExecStreams = 8

type execStream struct {
	cancel context.CancelFunc
}

// addExec reserves a stream id for a running exec. Bounded like transfers
// and forwards so one client cannot spawn unbounded processes.
func (c *connection) addExec() (uint32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.execs) >= maxExecStreams {
		return 0, false
	}
	c.nextStream++
	c.execs[c.nextStream] = &execStream{}
	return c.nextStream, true
}

func (c *connection) removeExec(stream uint32) {
	c.mu.Lock()
	delete(c.execs, stream)
	c.mu.Unlock()
}

func (c *connection) closeExecs() {
	c.mu.Lock()
	execs := make([]*execStream, 0, len(c.execs))
	for _, ex := range c.execs {
		execs = append(execs, ex)
	}
	c.mu.Unlock()
	for _, ex := range execs {
		ex.cancel()
	}
}

// execSink forwards one fd's bytes to the client as exec.output events,
// enforcing MaxExecOutput per stream via the runtime layer's cap (the
// runtime layer drops past the cap; here we just relay).
type execSink struct {
	c      *connection
	ctx    context.Context // cancelled when the exec stops; sends fail fast then
	stream uint32
	fd     int
}

func (s *execSink) Write(p []byte) (int, error) {
	// Fire and forget: a send failure (client gone, connection closing)
	// must not abort the command. Output is best effort; exec.end and the
	// audit trail still land.
	s.c.sendEvent(s.ctx, wire.TypeExecOutput, s.stream, wire.ExecOutput{
		Stream: s.stream,
		FD:     s.fd,
		Data:   base64.StdEncoding.EncodeToString(p),
	})
	return len(p), nil
}

func (c *connection) handleExecStart(ctx context.Context, req wire.Message) {
	var params wire.ExecStartRequest
	if err := req.DecodePayload(&params); err != nil {
		c.send(ctx, errorResponse(req, err))
		return
	}
	if params.Runtime == "" || len(params.Argv) == 0 {
		c.send(ctx, wire.NewErrorResponse(req, wire.CodeInvalidRequest, "runtime and argv are required"))
		return
	}
	rt, err := c.server.cfg.Registry.Get(params.Runtime)
	if err != nil {
		c.send(ctx, wire.NewErrorResponse(req, wire.CodeNotFound, err.Error()))
		return
	}

	stream, ok := c.addExec()
	if !ok {
		c.send(ctx, wire.NewErrorResponse(req, wire.CodeInvalidRequest, "too many running exec streams"))
		return
	}

	c.server.audit.write(AuditEntry{
		Event:    "exec",
		RemoteIP: hostOf(c.remoteIP),
		Runtime:  params.Runtime,
		Argv:     params.Argv,
		Detail:   "stream",
	})

	runCtx, cancel := context.WithCancel(ctx)
	// Cancel must be armed before the stream id is announced: a fast
	// exec.cancel racing the start response would otherwise hit a nil func.
	c.mu.Lock()
	c.execs[stream].cancel = cancel
	c.mu.Unlock()

	resp, _ := wire.NewResponse(req, wire.StreamResponse{Stream: stream})
	c.send(ctx, resp)

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer cancel()
		defer c.removeExec(stream)

		rreq := runtimes.ExecRequest{
			Argv:    params.Argv,
			Cwd:     params.Cwd,
			Env:     params.Env,
			Timeout: time.Duration(params.TimeoutMS) * time.Millisecond,
		}
		var result runtimes.ExecResult
		var runErr error
		if st, ok := rt.(runtimes.Streamer); ok {
			out := &execSink{c: c, ctx: runCtx, stream: stream, fd: 1}
			errw := &execSink{c: c, ctx: runCtx, stream: stream, fd: 2}
			result, runErr = st.StreamExec(runCtx, rreq, out, errw)
		} else {
			// No streaming support: run buffered, the end event still
			// reports the exit; cancel still works.
			result, runErr = rt.Exec(runCtx, rreq)
		}

		end := wire.ExecEnd{Stream: stream, ExitCode: result.ExitCode, Truncated: result.Truncated}
		switch {
		case errors.Is(runErr, runtimes.ErrTimeout):
			end.Error = runErr.Error()
		case runCtx.Err() != nil && ctx.Err() == nil:
			// exec.cancel (or a timeout context that isn't the exec cap)
			// stopped it: report as cancelled, not as a failed run.
			end.Cancelled = true
		case runErr != nil:
			end.Error = runErr.Error()
		}
		detail := ""
		if end.Cancelled || runCtx.Err() != nil {
			detail = "cancelled"
		}
		c.server.audit.write(AuditEntry{
			Event:   "exec_end",
			Runtime: params.Runtime,
			Detail:  detail,
		})
		c.sendEvent(ctx, wire.TypeExecEnd, stream, end)
	}()
}

func (c *connection) execCancel(req wire.Message) (wire.Message, error) {
	var params wire.ExecCancelRequest
	if err := req.DecodePayload(&params); err != nil {
		return wire.Message{}, err
	}
	c.mu.Lock()
	ex, ok := c.execs[params.Stream]
	c.mu.Unlock()
	if !ok {
		return wire.Message{}, &wire.Error{Code: wire.CodeNotFound, Message: "no such exec stream"}
	}
	c.server.audit.write(AuditEntry{Event: "exec_cancel", RemoteIP: hostOf(c.remoteIP)})
	if ex.cancel != nil {
		ex.cancel()
	}
	return wire.NewResponse(req, nil)
}
