# Controle Remoto

Turns your phone into a mouse, keyboard and media/power remote for a Windows PC.
A single `.exe` lives in the system tray; the phone just opens a web page (no app to install).

The app's UI is in Portuguese (pt-BR); labels below are quoted as they appear on screen.

## Install

1. Download `ControleRemoto.exe` from the latest [release](../../releases/latest)
   (`ControleRemoto-arm64.exe` only for ARM/Snapdragon PCs) and put it in a permanent folder,
   e.g. `C:\Programas\ControleRemoto\`.
2. Run it. On the first run:
   - Windows SmartScreen may warn about an unknown publisher → **More info → Run anyway**;
   - the Windows Firewall asks about network access → allow it on **Private networks**;
   - a page opens to **create the remote password**, then shows the QR code. The app also
     registers itself to **start with Windows**.
3. Scan the QR code with the phone (same Wi-Fi) and enter the password. In the phone's browser,
   use **Add to Home Screen** to get an app-like icon.

Left-clicking the tray icon shows the QR page again; right-clicking opens the menu.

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

Tray → **Editar atalhos** opens `%APPDATA%\ControleRemoto\config.json`. Each shortcut has a `name` and a `target`
(a website, a protocol such as `spotify:`, or a program such as `C:\\...\\app.exe`, with optional `args`).
The brand logo is picked from the target; to force one, set `"icon"` (e.g. `"youtube"`, `"netflix"`, `"steam"`).
Save and reload the page on the phone; no restart needed.

## Security

**Recommended setup:** install Tailscale and turn on **Aceitar só pelo Tailscale** (see below). On plain
Wi-Fi the connection is unencrypted HTTP, which the measures below limit but cannot fully fix:
someone who knows your Wi-Fi password and can tamper with traffic could still inject code into the
phone page or capture the remote password at pairing time.

- **Remote password**: min. 10 characters, common passwords and trivial patterns refused. Use one that
  differs from your Windows password; a short phrase works well. Changing it requires the current one.
  Every new phone needs it once; the QR code only contains the PC's address.
- **Phones never send a reusable secret**: at pairing each phone makes an Ed25519 key pair and the PC
  stores only the public key. Every connection signs a fresh random challenge, so a captured
  connection can't be replayed, and a copy of `config.json` can't be used to log in.
  A key only works over the path it was paired on (Wi-Fi or Tailscale). Phones unused for 90 days
  are forgotten. **Esquecer este PC** on the phone revokes its key on the PC too.
- **Guessing is throttled**: every attempt is counted before the password is checked, and only one
  check runs at a time. 5 attempts per device, then a lock that doubles each round (max 30 min);
  20 attempts in 10 min across everyone lock pairing for 10 min. Paired phones keep working.
- **Home network only**: a connection must arrive on a home-network adapter from inside that
  adapter's subnet. VPNs, VMs/WSL and other adapters, the internet and public IPv6 are refused,
  even if the router lets them through. Don't port-forward 8765 on your router.
- **Management page**: tray → **Celulares e senha** opens it with a secret generated at each launch;
  without it the page refuses to work, so other Windows users, other programs and port forwarders
  can't change the password or the phone list. It also only answers on `localhost`.
- **Browser attacks**: DNS rebinding (unknown Host names refused), cross-site requests and WebSockets
  (Origin checked), clickjacking (`X-Frame-Options`/CSP `frame-ancestors`), XSS (strict CSP, names
  shown as plain text, invisible/bidi characters stripped from phone names).
- **Robustness**: request timeouts, size limits, a log that rotates at 1 MB and rate-limited log
  lines for unauthenticated traffic. `config.json` is user-only and hand edits are never overwritten.
- **Releases**: built in CI with the latest Go patch release, tests and `govulncheck` must pass, the
  build job can't publish, actions are pinned to commit SHAs, and each release has `SHA256SUMS.txt`.
  The `.exe` is not code-signed (Windows shows "unknown publisher").

## Encryption with Tailscale (recommended)

[Tailscale](https://tailscale.com/download) (free for personal use) puts phone↔PC traffic in an encrypted
WireGuard tunnel, and also lets the remote work away from home.

1. Install Tailscale on the PC and on the phone, signed in to the same account.
2. Open the PC page (tray → **Conectar celular**): a **🔒 Tailscale** QR code appears; pair the phone with it.
   The phone's header then shows **Conectado · criptografado**.
3. Recommended: PC page → **Segurança** → **Aceitar só pelo Tailscale** turns plain Wi-Fi access off
   entirely. It can only be turned on while Tailscale is running; phones paired over Wi-Fi are removed
   and their connections dropped.

A connection counts as "via Tailscale" only if it arrives on the PC's Tailscale address **and** comes from
a Tailscale address (replies to those go back through the encrypted tunnel, so they can't be faked from
the LAN). **Liberar no firewall** adds a rule limited to the PC's Tailscale address and Tailscale's ranges.

## Troubleshooting

- **Phone can't connect**: tray → **Liberar no firewall**; in Settings → Network, set the network to **Private**.
- **Can't control an admin window** (Task Manager, installers): Windows blocks that for regular programs.
  Run the `.exe` as administrator if you need it.
- **Turning the PC on from the phone** isn't possible (no server while it's off). Use Wake-on-LAN with
  another app, or prefer **Suspender** (sleep) over shutting down.
- Logs: tray → **Ver log** (`%APPDATA%\ControleRemoto\controle-remoto.log`).

## Development

Requires Go and Node + pnpm. Builds the Windows executables from any OS:

```sh
./build.sh            # → dist/ControleRemoto.exe and dist/ControleRemoto-arm64.exe
VERSION=v1.2.3 ./build.sh   # embeds a version (shown in the tray tooltip and on the PC page)
```

On macOS/Linux, `cd server && go run .` runs in **simulation mode**: actions are logged instead of controlling the PC.
For live UI reload: `cd web && pnpm dev` (with the server running; add `--host` to try it from a phone).
Tests: `cd server && go test -race ./...`. Vulnerability scan: `govulncheck ./...` (also with `GOOS=windows`).

Layout:

- `web/`: phone UI and the PC page (Vite + TypeScript + Tailwind v4). Builds into `server/webdist`.
- `server/`: Go server (HTTP + WebSocket). `platform_windows.go` has SendInput, power, tray and autostart;
  `auth.go` has pairing, lockouts and the network checks.

## Releases

Every push to `main` (except docs-only changes) runs the tests and the vulnerability scan, builds both
executables and publishes a GitHub release tagged `v1.0.<run number>` with `SHA256SUMS.txt`.
To check a download on Windows: `Get-FileHash ControleRemoto.exe` and compare with the file.
See `.github/workflows/release.yml`.
