package server

import (
	"context"
	"time"

	"github.com/coder/websocket"
)

// revocationCheckInterval is how often a live per-device connection
// re-verifies its token against the device store. Revocation or rotation
// tears the connection down within one interval; the deferred cleanup in
// serve() closes its forwards, execs and resumable sessions with it.
const revocationCheckInterval = 2 * time.Second

// watchRevocation re-verifies the connection's device token against the
// store on a ticker. A device that disappears (revoke) or whose token no
// longer matches (rotate) gets its connection closed with a policy reason —
// before the fix, revocation only refused FUTURE connections while an
// authenticated session kept relaying indefinitely.
func (c *connection) watchRevocation(ctx context.Context) (stop func()) {
	wctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(revocationCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-wctx.Done():
				return
			case <-ticker.C:
				dev, ok := c.server.cfg.Devices.Verify(c.deviceToken)
				if !ok || dev.Name != c.deviceName {
					// revoked, or rotated into a different device entry
					c.server.audit.write(AuditEntry{Event: "device_revoked", RemoteIP: hostOf(c.remoteIP), Detail: c.deviceName})
					if c.server.cfg.DeviceEvent != nil {
						c.server.cfg.DeviceEvent("revoked", c.deviceName, hostOf(c.remoteIP))
					}
					c.conn.Close(websocket.StatusPolicyViolation, "device token revoked")
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
