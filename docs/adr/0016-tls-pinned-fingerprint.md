# ADR 0016: Built-in TLS with a pinned certificate fingerprint

Date: 2026-12-04
Status: Accepted

## Context

MexaRoot's security story so far: strong pairing tokens over an assumed
secure transport. For same-machine use the loopback binding is enough; for
desktop-to-phone use the README told users to ride an SSH tunnel. That is
one more tool to install and one more thing to get wrong, and it made
`-allow-non-loopback` the only direct-LAN path, with tokens doing all the
work on an unencrypted channel (commands, file contents, output — all
readable on the network).

## Decision

The daemon gains `-tls`: it generates a persistent self-signed certificate
(ECDSA P-256, 10 years, stored next to the token file, mode 0600 key) and
serves `wss`. Its SHA-256 DER fingerprint is printed at startup and carried
in every pairing offer as a `tls=<hex>` URI parameter.

The client pins the fingerprint: `mexaroot pair` posts its secret over the
same pinned TLS, stores the fingerprint next to the token file, and every
later connection upgrades `ws://` to `wss://` and refuses any certificate
whose hash differs. `VerifyConnection` compares exactly one certificate's
hash — there is no CA chain, no name verification, no trust store. The pin
is the whole trust decision, and it arrived out-of-band next to the pairing
secret (QR or pasted URI), which is the same property an SSH known-hosts
prompt tries to fake.

Plain HTTP remains the default for loopback; `-tls` is opt-in.

## Consequences

- Direct Wi-Fi/LAN use no longer needs an SSH tunnel.
- Rotating the certificate breaks every pinned client by design — delete
  `tls-cert.pem`/`tls-key.pem` and re-pair. A corrupt pair makes the daemon
  refuse to start rather than silently rotate (`internal/selftls.Ensure`).
- The fingerprint travels with the pair offer, so re-pairing re-binds trust.
- MITM at pairing time (same LAN, QR shown on the phone itself) remains out
  of scope, as before: the offer is only as trustworthy as the screen it is
  read from.
