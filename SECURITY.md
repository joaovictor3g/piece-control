# Security policy

Piece Control controls a PC remotely, so security reports are taken seriously.

## Supported versions

Only the [latest release](https://github.com/joaovictor3g/piece-control/releases/latest) receives fixes. Every push to `main` publishes a new release, so
fixes ship as soon as they're merged.

## Reporting a vulnerability

**Please don't open a public issue for security problems.**

Report it privately through GitHub: go to the repository's **Security** tab → **Report a vulnerability**
([direct link](https://github.com/joaovictor3g/piece-control/security/advisories/new)). Include:

- what an attacker can do, and from where (same Wi-Fi, Tailscale, another program on the PC…);
- steps to reproduce, and the version (tray tooltip or PC page);
- any logs or proof of concept.

You'll get an answer as soon as possible. Once a fix is released, the advisory is published with credit to you,
unless you prefer to stay anonymous.

## Scope

The design and its known limits are described in the [security model](docs/security.md). In particular, these are
known and out of scope:

- Plain Wi-Fi traffic is unencrypted HTTP. Use Tailscale + HTTPS against attackers who can read or modify it.
- Malware already running as your Windows user can control the PC without Piece Control.
- The `.exe` is not code-signed.
