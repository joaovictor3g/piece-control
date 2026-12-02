<p align="center">
  <img src="web/public/icon-192.png" width="96" height="96" alt="Piece Control logo">
</p>

<h1 align="center">Piece Control</h1>

<p align="center">
  Turn your phone into a TV-style remote for your Windows PC. No app to install: just scan a QR code.
</p>

<p align="center">
  <a href="https://github.com/joaovictor3g/piece-control/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/joaovictor3g/piece-control"></a>
  <a href="https://github.com/joaovictor3g/piece-control/actions/workflows/release.yml"><img alt="Build" src="https://img.shields.io/github/actions/workflow/status/joaovictor3g/piece-control/release.yml?branch=main"></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/badge/license-MIT-blue"></a>
</p>

---

Piece Control is a single `.exe` that sits in the Windows system tray and serves a web page to your phone.
From the couch you get a touchpad, a keyboard, media keys, app shortcuts and power controls, over your
home Wi-Fi or, with [Tailscale](https://tailscale.com), from anywhere over HTTPS.

- **Remote**: D-pad with OK, play/pause, volume, scrolling, Back, Alt+Tab and fullscreen.
- **Touchpad**: move, tap, two-finger scroll and right click, press-and-hold to drag.
- **Keyboard**: live typing (accents and emoji included) plus sticky Ctrl/Alt/Shift/Win.
- **Apps**: open any website, protocol (`spotify:`) or program from tiles with brand logos.
- **Power**: shut down, restart, sleep, lock, screen off and a sleep timer.
- **Secure by default**: password plus a one-time pairing code, per-phone keys, home-network-only access
  and optional HTTPS through Tailscale. See the [security model](docs/security.md).

> The app's interface is in Portuguese (pt-BR). The docs quote on-screen labels as they appear, with an
> English translation.

## Quick start

1. Download `PieceControl.exe` from the [latest release](https://github.com/joaovictor3g/piece-control/releases/latest)
   (`PieceControl-arm64.exe` for ARM/Snapdragon PCs).
2. Run it, allow it through the Windows Firewall, and create the remote password on the page that opens.
3. Scan the QR code with your phone and enter the password. Use **Add to Home Screen** for an app-like icon.

The [installation guide](docs/installation.md) covers each step, including the SmartScreen warning and the
recommended Tailscale + HTTPS setup.

## Documentation

| Guide | What's in it |
| --- | --- |
| [Installation](docs/installation.md) | First run, pairing a phone, Tailscale + HTTPS, updating and uninstalling |
| [Usage](docs/usage.md) | Every tab and gesture, the tray menu, the PC page and phone settings |
| [Configuration](docs/configuration.md) | `config.json`, custom shortcuts, brand icons, changing the port |
| [Security](docs/security.md) | Threat model, pairing, device keys, network rules and release integrity |
| [Troubleshooting](docs/troubleshooting.md) | Common problems and where to find the logs |
| [Development](docs/development.md) | Building from source, project layout, architecture, tests and releases |

## Requirements

- **PC**: Windows 10 or 11 (x64 or ARM64).
- **Phone**: any modern mobile browser (Safari, Chrome, Firefox, Samsung Internet).
- **Network**: phone and PC on the same home network, or both on the same Tailscale account.

## Contributing

Bug reports, ideas and pull requests are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first. To report a
security vulnerability, follow [SECURITY.md](SECURITY.md) instead of opening a public issue.

## License

[MIT](LICENSE) © Joao Victor
