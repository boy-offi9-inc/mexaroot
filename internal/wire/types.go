package wire

const (
	TypeHello          = "hello"
	TypeRuntimeList    = "runtime.list"
	TypeExecRun        = "exec.run"
	TypeExecStart      = "exec.start"
	TypeExecOutput     = "exec.output"
	TypeExecEnd        = "exec.end"
	TypeExecCancel     = "exec.cancel"
	TypeSessionStart   = "session.start"
	TypeSessionList    = "session.list"
	TypeSessionAttach  = "session.attach"
	TypeSessionInput   = "session.input"
	TypeSessionResize  = "session.resize"
	TypeSessionClose   = "session.close"
	TypeSessionOutput  = "session.output"
	TypeSessionExit    = "session.exit"
	TypeFilePush       = "file.push"
	TypeFilePull       = "file.pull"
	TypeFileDone       = "file.done"
	TypeForwardOpen    = "forward.open"
	TypeForwardData    = "forward.data"
	TypeForwardClose   = "forward.close"
	TypeForwardClosed  = "forward.closed"
	TypeForwardFailure = "forward.failure"
	TypePing           = "ping"
)

const (
	CapabilityExec      = "exec"
	CapabilitySession   = "session"
	CapabilityFile      = "file"
	CapabilityForward   = "forward"
	CapabilityKeepalive = "keepalive"
)

func RequiredCapability(msgType string) (string, bool) {
	switch msgType {
	case TypeHello, TypeRuntimeList:
		return "", true
	case TypeExecRun:
		return CapabilityExec, true
	case TypeExecStart, TypeExecCancel:
		return CapabilityExec, true
	case TypeSessionStart, TypeSessionList, TypeSessionAttach, TypeSessionInput, TypeSessionResize, TypeSessionClose:
		return CapabilitySession, true
	case TypeFilePush, TypeFilePull:
		return CapabilityFile, true
	case TypeForwardOpen, TypeForwardData, TypeForwardClose:
		return CapabilityForward, true
	case TypePing:
		return CapabilityKeepalive, true
	default:
		return "", false
	}
}
