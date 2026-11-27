# Piece Control

Turns your phone into a TV-style remote for a Windows PC: touchpad, keyboard, media keys, app shortcuts
and power controls. A single `.exe` lives in the system tray; the phone just opens a web page (no app to
install). Formerly "Controle Remoto"; settings from that version are migrated automatically.

The app's UI is in Portuguese (pt-BR); labels below are quoted as they appear on screen.

## Install

1. Download `PieceControl.exe` from the latest [release](../../releases/latest)
   (`PieceControl-arm64.exe` only for ARM/Snapdragon PCs).
2. Run it. On the first run:
   - Windows SmartScreen may warn about an unknown publisher → **More info → Run anyway**;
   - if it isn't already in a safe folder, it offers to move itself to
     `%LOCALAPPDATA%\Programs\PieceControl` (accept: other Windows users can't tamper with it there);
   - the Windows Firewall asks about network access → **Allow**;
   - a page opens to **create the remote password**, then shows the QR code. The app also registers
     itself to **start with Windows**.
3. Scan the QR code with the phone and enter the password. In the phone's browser, use
   **Add to Home Screen** to get an app-like icon.

Left-clicking the tray icon opens the PC page again; right-clicking opens the menu.

## Features

- **Controle** (remote): D-pad with OK (arrows/Enter), play/pause, volume, page scroll, Back (Esc), Alt+Tab, fullscreen.
- **Touchpad**: 1 finger moves, tap clicks, 2 fingers scroll, 2-finger tap = right click, press and hold = drag,
  plus a strip on the right edge for one-finger scrolling.
- **Keyboard** (header button, works on any tab): live typing (accents and emoji included) and sticky
  Ctrl/Alt/Shift/Win: tap Ctrl, then T = Ctrl+T.
- **Apps**: search or open a URL, shortcut tiles with brand logos, tab/zoom and window controls.
- **Energia** (power): shut down, restart, sleep (hold to confirm), lock, turn the screen off and a
  **sleep timer** (shut down or sleep in 15 min to 2 h).

## Custom shortcuts

Tray → **Editar atalhos** opens `%APPDATA%\PieceControl\config.json`. Each shortcut has a `name` and a `target`
(a website, a protocol such as `spotify:`, or a program such as `C:\\...\\app.exe`, with optional `args`).
The brand logo is picked from the target; to force one, set `"icon"` (e.g. `"youtube"`, `"netflix"`, `"steam"`).
Save and reload the page on the phone; no restart needed.

## Recommended setup: Tailscale + HTTPS

[Tailscale](https://tailscale.com/download) (free for personal use) puts phone↔PC traffic in an encrypted
WireGuard tunnel and lets the remote work away from home.

1. Install Tailscale on the PC and on the phone, signed in to the same account.
2. In the [Tailscale admin console → DNS](https://login.tailscale.com/admin/dns), enable **HTTPS Certificates**
   (MagicDNS must be on). Piece Control then gets a certificate for the PC's `*.ts.net` name and serves the
   remote over HTTPS on port 8766. Note: certificates are public, so the PC's name and your tailnet name
   appear in Certificate Transparency logs.
3. Open the PC page: the **🔒 HTTPS** QR code is selected by default. Pair the phone with it.
   Its header then shows **Conectado · criptografado**.
4. PC page → **Segurança** → **Aceitar só pelo Tailscale** turns plain Wi-Fi access off entirely. It can only be
   turned on while Tailscale is running; phones paired over Wi-Fi are removed and their sessions dropped.

Without HTTPS certificates the Tailscale QR code uses plain HTTP inside the (already encrypted) tunnel.

## Security

On plain Wi-Fi the connection is unencrypted HTTP. The measures below limit what an attacker on your network
can do, but only the Tailscale setup above protects against someone who can read or tamper with Wi-Fi traffic.

- **Pairing needs two things**: the remote password **and** a single-use code shown on the PC (inside the QR code,
  or typed by hand). A password captured on the network is useless without a fresh code from the screen; a code
  works once, expires after 10 minutes and allows 3 password tries. Without a valid code no password is checked.
- **Remote password**: min. 10 characters; common passwords, decorated common words and trivial patterns are refused.
  Use one that differs from your Windows password; a short phrase works well. Changing it requires the current one,
  and by default disconnects every phone.
- **Phones never send a reusable secret**: each phone makes a key pair at pairing and the PC stores only the public
  key. Every connection signs a fresh random challenge. Over HTTPS the phone's private key is non-extractable
  (WebCrypto P-256 in IndexedDB), so not even injected scripts can copy it; over plain HTTP it's an Ed25519 key in
  browser storage. A key only works over the path it was paired on (Wi-Fi or Tailscale); phones unused for 90 days
  are forgotten; **Esquecer este PC** on the phone revokes its key on the PC too; edits to `config.json` (e.g.
  deleting a phone) take effect immediately, including for open sessions.
- **Guessing is throttled**: every attempt is counted before anything is checked, one password check runs at a
  time, 5 attempts per device then a doubling lock (max 30 min), 20 per 10 min overall. The PC page's own password
  check has a separate limit, so someone on the network can't lock you out of changing it. Refused attempts are
  listed on the PC page (**Celulares**).
- **Home network only**: a connection must arrive on a real Ethernet/Wi-Fi adapter (checked with Windows' adapter
  type, not just its name) from a private address inside that adapter's subnet. VPNs, VMs/WSL, the internet and
  public IPv6 addresses are refused, even if the router lets them through. Don't port-forward 8765 on your router.
  Traffic relayed by port forwarders on the PC is refused in Tailscale-only mode.
- **PC page**: the tray opens it with a one-time ticket that the page trades for a per-launch key kept only in that
  browser tab, so the key never sits in browser history. Without it the page refuses to work; other Windows users,
  other programs and port forwarders can't change the password or the phone list. A second launch only trusts an
  instance that proves it knows this user's key.
- **Browser attacks**: DNS rebinding (unknown Host names refused), cross-site requests and WebSockets (Origin
  checked), clickjacking (`X-Frame-Options`/CSP `frame-ancestors`), XSS (strict CSP, names shown as plain text,
  invisible/bidi characters stripped from phone names).
- **Robustness**: connection caps per address and overall, request timeouts, size limits, a log that rotates at
  1 MB and rate-limited log lines for unauthenticated traffic. `config.json` is user-only.
- **Releases**: built in CI with the latest Go patch release; tests, `govulncheck` and `pnpm audit` must pass; the
  build job can't publish; actions are pinned to commit SHAs; Dependabot proposes updates; each release has
  `SHA256SUMS.txt`. The `.exe` is not code-signed (Windows shows "unknown publisher").

## Troubleshooting

- **Phone can't connect**: tray → **Liberar no firewall**; in Settings → Network, set the network to **Private**.
- **No Tailscale QR code**: Tailscale must be running on the PC. For HTTPS, see the **Segurança** tab on the PC page.
- **Can't control an admin window** (Task Manager, installers): Windows blocks that for regular programs.
- **Turning the PC on from the phone** isn't possible (no server while it's off). Use Wake-on-LAN with
  another app, or prefer **Suspender** (sleep) over shutting down.
- Logs: tray → **Ver log** (`%APPDATA%\PieceControl\piece-control.log`).

## Development

Requires Go and Node + pnpm. Builds the Windows executables from any OS:

```sh
./build.sh                  # → dist/PieceControl.exe and dist/PieceControl-arm64.exe
VERSION=v1.2.3 ./build.sh   # embeds a version (shown in the tray tooltip and on the PC page)
```

On macOS/Linux, `cd server && go run .` runs in **simulation mode**: actions are logged instead of controlling the PC.
For live UI reload: `cd web && pnpm dev` (with the server running; add `--host` to try it from a phone).
Tests: `cd server && go test -race ./...`. Vulnerability scan: `govulncheck ./...` (also with `GOOS=windows`).

Layout:

- `web/`: phone UI and the PC page (Vite + TypeScript + Tailwind v4). Builds into `server/webdist`.
- `server/`: Go server (HTTP/HTTPS + WebSocket). `auth.go`: network checks, PC-page protection, passwords, device
  auth, limits. `pairing.go`: pairing codes and launch tickets. `tailscale.go`: HTTPS certificates.
  `platform_windows.go`: SendInput, power, tray, autostart, firewall, safe install location.

## Releases

Every push to `main` (except docs-only changes) runs the tests and the vulnerability scans, builds both
executables and publishes a GitHub release tagged `v1.0.<run number>` with `SHA256SUMS.txt`.
To check a download on Windows: `Get-FileHash PieceControl.exe` and compare with the file.
See `.github/workflows/release.yml`.
