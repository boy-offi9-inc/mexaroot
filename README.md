<div align="center">

<img src="docs/assets/logo.svg" alt="mexaroot — one daemon, every runtime, your phone" width="560" />

[![CI](https://img.shields.io/github/actions/workflow/status/boy-offi9-inc/mexaroot/ci.yml?branch=main&style=flat-square&label=CI&logo=githubactions&logoColor=white)](https://github.com/boy-offi9-inc/mexaroot/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.22%2B-111111?style=flat-square&logo=go&logoColor=00ADD8)](go.mod)
[![License](https://img.shields.io/badge/License-Apache%202.0-111111?style=flat-square)](LICENSE)
![Platform](https://img.shields.io/badge/Platform-Termux%20·%20Android%20·%20Linux%20·%20macOS%20·%20Windows-111111?style=flat-square)

**One authenticated daemon linking Termux, proot distros, and your PC.**

`exec` · `shell` · `push` / `pull` · `status` · `doctor` — over one protocol, through one process.

</div>

---

Running a command inside a proot distro from your PC, moving files between devices, or keeping a service alive in the background usually means combining SSH, rsync, wake locks, and hand-written proot invocations. Mexaroot replaces all of that with **one protocol and one tool**.

```
PC ──SSH tunnel──▶ mexarootd (Termux)
                     ├─ termux (native, Android)
                     ├─ host (native, desktop)
                     ├─ ubuntu (proot-distro)
                     ├─ ubuntu-proroot (Proroot)
                     └─ …any runtime that registers
```

## Why it looks like this

- **One long-lived process** instead of many children — respects Android's background process limits instead of fighting them.
- **A versioned wire protocol** with capability negotiation — older and newer peers interoperate.
- **Secure by default** — loopback binding, pairing tokens with constant-time comparison and owner-only file permissions, and opt-in TLS where the client pins the daemon's certificate fingerprint (no CA needed). No shell interpolation anywhere.
- **Swappable runtimes** behind stable interfaces — native Termux, proot-distro, and Proroot today; more tomorrow.
- **Sessions that survive a dropped connection** — shells keep running across Wi-Fi drops for a grace window; `mexaroot attach` replays the buffered output and carries on.

## Install

On Termux, one line — no Go toolchain needed. It resolves the latest release,
verifies the SHA-256 against `checksums.txt`, and installs both binaries into
`$PREFIX/bin`:

```sh
curl -fsSL https://raw.githubusercontent.com/boy-offi9-inc/mexaroot/main/scripts/install-termux.sh | sh
```

Pin a version with `MEXAROOT_VERSION=v0.2.0 sh`. Anywhere else, download a
prebuilt release from the
[Releases page](https://github.com/boy-offi9-inc/mexaroot/releases) — archives for
linux/amd64, linux/arm64, darwin/arm64 and windows/amd64, each containing both
`mexaroot` (client) and `mexarootd` (daemon), plus a `checksums.txt` to verify
against. Or install with Go:

```sh
go install github.com/boy-offi9-inc/mexaroot/cmd/mexaroot@latest
go install github.com/boy-offi9-inc/mexaroot/cmd/mexarootd@latest
```

Or build from source (Go 1.22+):

```sh
git clone https://github.com/boy-offi9-inc/mexaroot.git
cd mexaroot
go build -o mexarootd ./cmd/mexarootd
go build -o mexaroot ./cmd/mexaroot
```

Copy `mexarootd` wherever you want the daemon to run (phone or desktop) and `mexaroot` wherever you'll drive it from. Client builds are checked for `linux/amd64`, `darwin/arm64`, and `windows/amd64`:

```sh
GOOS=linux   GOARCH=amd64 go build -o mexaroot ./cmd/mexaroot
GOOS=darwin  GOARCH=arm64 go build -o mexaroot ./cmd/mexaroot
GOOS=windows GOARCH=amd64 go build -o mexaroot.exe ./cmd/mexaroot
```

## Desktop install

The daemon is the same binary on every OS. It is long-lived, binds `127.0.0.1:8750` by default, and runs the native host runtime. Clients connect with `mexaroot -url ws://127.0.0.1:8750/ws` and a pairing token from `mexarootd -print-token` (or `MEXAROOT_TOKEN`).

Pass `-audit-log FILE` to have the daemon append a JSON Lines audit log (created with mode `0600`) of connections, failed handshakes, executed commands (runtime and argv) and interactive-session starts. It is off by default, and a failed write never breaks the request it was recording.

### Linux

Build both binaries, install them under `/usr/local/bin`, then install the shipped systemd unit. For a system-wide service that survives reboots:

```sh
sudo install -m 0755 mexarootd mexaroot /usr/local/bin/
sudo cp contrib/mexaroot.service /etc/systemd/system/mexaroot.service
# edit User= to the account that should own the pairing token
sudo systemctl daemon-reload
sudo systemctl enable --now mexaroot
```

`contrib/mexaroot.service` sets `Restart=on-failure`, `NoNewPrivileges=yes`, and `ExecStart=/usr/local/bin/mexarootd -addr 127.0.0.1:8750`. Check logs with `journalctl -u mexaroot -f`. For a per-user service with no root, copy the same unit into `~/.config/systemd/user/mexaroot.service`, drop the `User=` line, then run `systemctl --user enable --now mexaroot` and `loginctl enable-linger "$USER"` so it starts at boot without a login session.

### macOS

Build for `darwin/arm64` and install to `/usr/local/bin`. There is no systemd unit for macOS; a launchd agent in `~/Library/LaunchAgents/` is the equivalent. Create `~/Library/LaunchAgents/dev.mexaroot.mexarootd.plist` with `ProgramArguments` pointing at `/usr/local/bin/mexarootd -addr 127.0.0.1:8750`, `RunAtLoad` true, and `KeepAlive` true, then load it:

```sh
launchctl load ~/Library/LaunchAgents/dev.mexaroot.mexarootd.plist
```

The agent starts on login and restarts on failure. Pair and connect exactly as on Linux; the loopback default and token file path are unchanged.

### Windows

Build `mexaroot.exe` and `mexarootd.exe` with `GOOS=windows GOARCH=amd64`. The
daemon talks the Windows service protocol (`golang.org/x/sys/windows/svc`), so
`sc create` works directly: the service manager can start and stop it like any
native service. Register it from an elevated prompt:

```bat
sc create mexarootd binPath= "C:\Program Files\mexaroot\mexarootd.exe -addr 127.0.0.1:8750" start= auto
sc start mexarootd
sc query mexarootd
```

`start= auto` survives reboot, and Windows restarts the service on failure through its default recovery policy (set explicitly with `sc failure mexarootd reset= 0 actions= restart/5000` if needed). Remove it with `sc stop mexarootd && sc delete mexarootd`. Started from a terminal, the daemon behaves as a plain console program. See ADR 0014. Client commands are the same from PowerShell, e.g. `mexaroot.exe exec host -- hostname` (the native runtime is `host` outside Android, `termux` inside Termux). Interactive shell is the one exception: it needs a pseudo-terminal, which is implemented on Linux, macOS and Android but not yet on Windows (ConPTY support is open on the roadmap); `exec`, `push`, `pull`, `status` and `doctor` all work.

On all three, a desktop daemon is reachable from another machine through the same SSH tunnel documented below; loopback binding is kept by default.

## Quick start

Start the daemon in Termux:

```sh
mexarootd
```

First start creates a pairing token and stores it owner-only. Print it to pair a client:

```sh
mexarootd -print-token
```

**Per-device tokens.** Instead of sharing one token, give every device its own, so a lost laptop can be revoked without re-pairing the others. Start the daemon with a device store:

```sh
mexarootd -devices                  # store next to the shared token
mexarootd -devices /path/devices.json
```

Manage devices without stopping the daemon (the file is written atomically, so the running daemon picks changes up on the next handshake):

```sh
mexarootd devices add phone                        # read-only: list runtimes and sessions, nothing else
mexarootd devices add laptop -capabilities exec,files
mexarootd devices add workhorse -all               # everything
mexarootd devices set laptop -capabilities shell   # grant or narrow later
mexarootd devices list
mexarootd devices rotate phone                     # new token; the old one stops working
mexarootd devices revoke laptop                    # gone immediately
```

**Capabilities.** New devices start **read-only** — they may connect, list runtimes and sessions, and do nothing else (the ttyd lesson: safe is the default, power is opt-in). Grant explicitly: `exec` (run commands), `shell` (PTY sessions), `files.read` / `files.write` (pull / push), `forward` (port forwarding), with the `files` shorthand for both and `-all` for everything. The hello response advertises only what the device may use, and anything outside the whitelist answers `forbidden`. Devices created before capabilities existed keep full access until you run `devices set` on them.

With `-devices` set, a hello may authenticate with the shared token *or* any live device token. Drop the shared token entirely by pointing `-token-file` at an empty file — then only device tokens work. Device authentications land in the audit log as a `device_auth` event carrying the device name.

**Pairing a new device.** On the daemon, print an offer (QR + URI, single use, expires):

```sh
mexarootd -pair                            # read-only device
mexarootd -pair -pair-caps exec,shell      # or grant more up front
```

On the new device, scan the QR or paste the URI:

```sh
mexaroot pair mexaroot://pair?host=…&secret=…    # saves the token as this machine's default
```

The offer carries a 128-bit-class single-use secret — not a PIN — so there is nothing to brute-force. The paired token lands in the normal device store, scoped to the capabilities you chose, revocable and rotatable like any other.

Then from the PC. Easiest path: run the daemon with `-tls` — it generates a
self-signed certificate, prints its SHA-256 fingerprint, and embeds that
fingerprint in the pair offer (`mexaroot://pair?…&tls=…`). The client pins it
from then on, so a direct LAN connection is encrypted without any CA or SSH:

```sh
mexarootd -allow-non-loopback -tls -pair      # on the phone
```

Without TLS, use an SSH tunnel (the daemon listens on `127.0.0.1:8750` and
refuses anything else unless `-allow-non-loopback` is set):

```sh
ssh -p 8022 -L 8750:127.0.0.1:8750 <phone>
```

```sh
export MEXAROOT_TOKEN=<token>

mexaroot runtimes                              # what's registered
mexaroot exec host -- uname -a                # run a command (termux inside Termux on Android)
mexaroot exec --stream host -- tail -f app.log # live output; Ctrl-C cancels the remote command
mexaroot exec --notify host -- make release     # phone notification when the long command finishes
mexaroot shell ubuntu                          # interactive shell (PTY, resize, TERM forwarded)
mexaroot sessions                              # resumable sessions that survived a disconnect
mexaroot attach 3                              # re-attach to session 3; buffered output is replayed
mexaroot forward 8080 127.0.0.1 3000           # reach a dev server on the daemon device from the PC
mexaroot push ubuntu report.pdf /root/         # file in
mexaroot pull ubuntu /root/out.log out.log     # file out
mexaroot clipboard copy host /root/token.txt   # remote file -> phone clipboard
mexaroot clipboard paste host notes.txt        # phone clipboard -> remote file
mexaroot status                                # version, protocol, capabilities, latency
mexaroot doctor                                # checks each link in the chain, suggests fixes
```

Shell with no runtime argument opens a numbered menu. `-json` works on `runtimes`, `exec`, `status`, and `doctor`. Completions: `source <(mexaroot completion bash)` (zsh and fish too). Colors follow the terminal, with `-no-color` / `NO_COLOR` / `FORCE_COLOR` to override.

**File transfer details:** remote paths resolve *inside the runtime's filesystem* (`/root/…` is the distro's root, not Android's), escapes are refused, and every transfer is size- and SHA-256-verified by both ends. Cap: 256 MiB. Prefer `MEXAROOT_TOKEN` or `-token-file <path>` over `-token <token>` - a token on the command line is visible to any local user who can read the process list.

Installed proot-distro distros register automatically by alias (`mexaroot exec ubuntu -- cat /etc/os-release`); with a Proroot launcher on the path, each also registers as `<alias>-proroot`.

**Exec output limit:** `exec` keeps at most 8 MiB of stdout and 8 MiB of stderr in memory; anything past that is discarded while the command still runs to completion (exit codes and timeouts unaffected). When output was cut, the response carries `truncated: true` (visible in `-json`) and the client prints a note on stderr — a runaway `yes` can't grow the daemon's heap.

## Keeping the daemon alive

The daemon holds a Termux wake lock while it runs (`-wake-lock=false` to disable). For automatic restart after a crash, run it under termux-services:

```sh
pkg install termux-services
mexarootd -install-service
sv-enable mexarootd
```

Restart Termux once after installing termux-services. The service installs disabled; `sv-disable mexarootd` stops it, logs live in `$PREFIX/var/log/sv/mexarootd/current`, and `mexarootd -uninstall-service` removes it.

Android 12+ may also kill background child processes:

- **Android 14+**: Developer options → *Disable child process restrictions*.
- **Android 12L/13** (USB debugging from a computer):

  ```sh
  adb shell settings put global settings_enable_monitor_phantom_procs false
  ```

- **Android 12**:

  ```sh
  adb shell "/system/bin/device_config set_sync_disabled_for_tests persistent"
  adb shell "/system/bin/device_config put activity_manager max_phantom_processes 2147483647"
  ```

Also set Termux's battery usage to *Unrestricted* in system settings.

## Documentation

| Doc | Covers |
|---|---|
| [MCP server](docs/MCP.md) | `mexaroot mcp`: expose the phone's runtimes to AI agents, with read-only mode and an allowlist |
| [Wire protocol](protocol/PROTOCOL.md) | Message shapes, handshake, capability negotiation, chunked file transfer, session resume |
| [ADR index](docs/adr/README.md) | Thirteen architecture decisions and why each was made |
| [Systemd unit](contrib/mexaroot.service) | Reboot-survivable desktop daemon install on Linux |
| [Security policy](SECURITY.md) | How to report vulnerabilities |
| [Contributing](CONTRIBUTING.md) | House style and workflow |

## Development

```sh
go build ./...
go vet ./...
go test -race ./...
```

Entrypoints live under `cmd/`, internal packages under `internal/`. The version is injected at build time:

```sh
go build -ldflags "-X github.com/boy-offi9-inc/mexaroot/internal/version.Version=1.0.0" ./cmd/mexarootd
```

## Status

Pre-release, actively developed. The architecture, wire protocol, file transfer, and desktop daemon installs (systemd unit, launchd agent, `sc.exe` recipe) are implemented and tested (race-detector clean across 15 packages); desktop sessions work against the loopback daemon today.

## License

Apache License 2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE).
