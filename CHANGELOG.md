# Changelog

All notable changes to mexaroot are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); the project has not
reached 1.0, so breaking changes are marked directly rather than with major
version bumps.

## Unreleased

## v0.2.5 - 2026-12-17

### Fixed
- Clipboard sync and `exec --notify` crashed the client on Termux with
  `SIGSYS: bad system call`: their `termux-clipboard-*` and
  `termux-notification` lookups and invocations reached `faccessat2`
  (arm64 syscall 439) through `exec.LookPath` and bare-name
  `exec.CommandContext`, which Termux's seccomp filter kills. All
  client-side helper lookups now resolve through `internal/executil`
  and exec absolute paths.
- A daemon running on Termux crashed with the same SIGSYS whenever a
  client exec'd a bare command name: `hostexec` passed the name to
  `exec.CommandContext` unchanged, triggering the same eager LookPath.
  Bare names are now resolved with `executil.Find` (separator-containing
  names pass through; failed lookups keep the not-found error).

## v0.2.4 - 2026-12-16

### Added
- `mexaroot clipboard copy|paste <runtime> <path>` syncs a runtime file with
  the Termux clipboard: `copy` pulls a remote text file (1 MiB cap) into
  `termux-clipboard-set`, `paste` pushes `termux-clipboard-get` into a remote
  file. Without the `termux-api` package it prints one hint and fails without
  touching the connection.

## v0.2.3 - 2026-12-14

### Fixed
- Oversized shell input no longer kills the session: stdin is chunked into
  512 KiB frames, so pasting megabytes into `mexaroot shell` keeps the
  connection alive instead of tripping the daemon's 1 MiB websocket read
  limit and tearing the connection down.
- Buffered `exec` now delivers output past 1 MiB. The response frame (up to
  8 MiB stdout plus 8 MiB stderr) exceeded the client's websocket read
  limit, which closed the connection with `exec.run: connection closed`
  instead of returning the result; the client read limit now covers the
  documented per-stream cap.

### Added
- `mexaroot exec --notify` sends a best-effort notification when the command
  finishes (exit code and duration; " (cancelled)" on cancel). Works in
  before-or-after-runtime flag positions and alongside `--stream`; without
  Termux:API installed it prints one stderr hint and never affects the result.
- Wire-level regression battery for the session surface (malformed payloads,
  giant frames, geometry abuse, attach conflicts, the 16-session cap) and a
  live PTY integration test over the full wire path (echo, resize, TERM, exit).

## v0.2.2 - 2026-12-13

### Security
- Built-in TLS with a pinned certificate fingerprint: `mexarootd -tls` serves
  `wss` with a persistent self-signed certificate (ECDSA P-256, key mode 0600,
  stored next to the token file; a corrupt pair refuses to start rather than
  silently rotating), prints the SHA-256 fingerprint and embeds it in pair
  offers as `tls=<hex>`. `mexaroot pair` posts its secret over pinned TLS and
  saves the fingerprint next to the token; later connections upgrade `ws://`
  to `wss://` and refuse any other certificate — the pin is the whole trust
  decision, no CA or name verification involved. Direct LAN use no longer
  needs an SSH tunnel (ADR 0016).
- Per-device capabilities: device tokens carry a whitelist (`exec`, `shell`,
  `files.read`, `files.write`, `forward`) and the message router refuses
  anything outside it with `forbidden`. New devices start read-only; the hello
  advertises exactly what the device may use. `mexarootd devices add|set`
  grants capabilities; existing devices keep full access until narrowed.
- File push and pull now open every path through `os.Root`, so even a symlink
  planted inside a runtime's file system cannot redirect transfers outside the
  root. Path resolution rejects escapes before the syscall as before; the
  kernel now enforces it too. Regression tests cover symlink escapes in both
  directions.
- `ci.yml` grants each job the minimum GitHub token permissions (read-only
  contents) instead of the org default.

### Added

- `mexaroot exec --notify`: posts a Termux notification (exit code and
  duration) when the remote command completes, so a phone can start a long
  job, lock the screen and come back when it is done. Best-effort: without
  the Termux:API app and `termux-api` package the command result is
  unaffected and one stderr hint explains the setup. The flag works in both
  `--stream` and buffered exec, before or after the runtime.
- `mexarootd -detach-grace <duration>`: how long a detached shell session
  survives without a connection before it is closed (default 5m). Surfaces
  the existing registry knob as a flag, so sessions can ride out long phone
  doze windows.
- Termux install script: `scripts/install-termux.sh` — resolves the latest
  release (or `MEXAROOT_VERSION`), verifies the SHA-256 against
  `checksums.txt`, installs both binaries into `$PREFIX/bin`, and aborts
  before writing anything on download or checksum failure. Documented as the
  one-line Termux install in the README.
- Pairing flow: `mexarootd -pair` prints a QR code plus the same offer as a
  `mexaroot://pair?host=…&secret=…` URI. `mexaroot pair <uri>` consumes the
  offer (single use, TTL-bound, constant-time checked) and saves the minted,
  capability-scoped device token as the client's default. Pairing
  consumption and failures are audit-logged; the secret never appears in
  logs.
- Per-device tokens: `mexarootd -devices` enables a device token store and
  `mexarootd devices add|list|revoke|rotate` manages it without stopping the
  daemon. A hello may authenticate with the shared token or any live device
  token; pointing `-token-file` at an empty file runs device-only. Device
  authentications appear in the audit log as `device_auth` events with the
  device name.
- Streaming exec: `exec.start`/`exec.output`/`exec.end`/`exec.cancel` run a
  command with live output (fd-tagged chunks, 8 MiB per-stream cap) and
  cancel it mid-flight. `exec.cancel` is answered on a fast lane — never
  queued behind running execs — so a stuck command can always be stopped.
  Client: `mexaroot exec --stream <runtime> [--] cmd…` prints output as it
  is produced and Ctrl-C cancels the remote command.

- Port forwarding: `mexaroot forward LOCAL_PORT HOST PORT` relays local TCP
  connections to a host reachable from the daemon device, over the same
  WebSocket connection. Loopback targets by default; `-forward-allow` on the
  daemon permits other hosts. New `forward` capability and `forward.*` messages
  (documented in `protocol/PROTOCOL.md`).
- Session resume and reattach: sessions survive the connection that started
  them for a grace window (five minutes by default) with output buffered while
  detached. `mexaroot sessions` lists them and `mexaroot attach STREAM`
  replays the buffer and continues the session — shells survive Wi-Fi drops.
  New `session.list` and `session.attach` messages (documented in
  `protocol/PROTOCOL.md`).
- Windows service support: `mexarootd.exe` implements the Windows service
  protocol (`golang.org/x/sys/windows/svc`), so `sc create` starts and stops
  the daemon like any native service instead of failing with error 1053
  (ADR 0014).

### Fixed

- File transfer errors no longer double-wrap: a classified wire error passed
  through `doneEvent` produced `internal: internal: …` on the client. Wire
  errors now survive `fileError` and `doneEvent` unchanged, with regression
  tests.
- `mexaroot status` shows the URL actually dialed (upgraded to `wss://` when
  a TLS pin is saved) instead of the raw configured `ws://` address.
- The MCP server hides `push` from devices without the write grant: the hello
  now advertises `files.write` alongside the coarse `file` capability, so
  read-only devices see `pull` but not a push tool that would only fail.

- Termux crash at startup: the daemon died with `SIGSYS: bad system call` on
  Android because Go 1.26's `exec.LookPath` reaches the filesystem through
  `faccessat2` (arm64 syscall 439), which Termux's seccomp filter does not
  allow. The wake-lock lookup triggered it before the listener ever started.
  Executable lookups now walk the PATH with `os.Stat`
  (`internal/executil`), which only uses allowed syscalls; a re-built arm64
  binary contains no reachable `faccessat2` call (verified against the
  disassembly).

### Changed

- Project health: govulncheck runs in CI (plus a manual run today reports no
  vulnerabilities), GitHub Actions are pinned to commit SHAs, Dependabot
  watches Go modules and actions weekly, bug/feature/PR templates exist, and
  the wire decoder is fuzzed (`internal/wire/fuzz_test.go`; the seed corpus
  runs in CI, live fuzzing found and drove out one over-strict round-trip
  assertion, no decoder bugs). The README now recommends `MEXAROOT_TOKEN` or
  `-token-file` over `-token`, which is visible in the process list.
- Dependencies: `golang.org/x/term` v0.47.0 -> v0.48.0 and
  `golang.org/x/sys` v0.49.0 -> v0.50.0. `coder/websocket` and
  `creack/pty` were already at latest. Verified with `go build`, `go vet`
  and the full test suite on Go 1.27.4.

## 0.1.0 - unreleased

The first tagged release: one authenticated daemon bridging Termux, proot
distros and a PC, with a matching client.

### Added

- Runtimes: native (`termux` inside Termux, `host` on desktop), proot-distro
  and Proroot, with `runtimes.list` discovery.
- `exec.run`: run a command in a runtime with cwd, env and timeout; output is
  capped at 8 MiB per stream and responses carry `truncated` when the cap cut
  anything off.
- Interactive PTY sessions (`session.start/input/resize/close`) with
  keepalive; verified on Linux/Termux.
- File transfer (`file.push`/`file.pull`): 256 MiB cap, SHA-256 verified,
  chunked over binary WebSocket frames.
- Wire protocol: length-prefixed JSON messages over WebSocket with protocol
  version negotiation and capability advertisement.
- Auth: shared pairing token (`-print-token`, `MEXAROOT_TOKEN`, token file)
  compared with a constant-time equality check.
- Client CLI (`mexaroot`): exec, shell, push, pull, status, doctor, `-json`
  output, shell completion.
- Daemon CLI (`mexarootd`): `-addr`, `-token-file`, `-allow-non-loopback`,
  `-audit-log FILE` (JSON Lines audit of connections, failed handshakes,
  executed commands and session starts, off by default, mode 0600),
  `-wake-lock`, termux-services install/uninstall.
- Handshake-failure rate limiting: 5 failed handshakes from one IP in a
  rolling minute puts the host on a 30-second cooldown (loopback exempt).
- MCP server (`mexaroot mcp`): expose the runtimes to AI agents over
  stdio, with `-read-only` and an `-allow` allowlist (`docs/MCP.md`).
- Security policy (`SECURITY.md`), 13 ADRs, CI (gofmt, vet, race-tested
  tests, cross-build matrix).
