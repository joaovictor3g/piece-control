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

- **Remote password** (min. 6 characters), created on first run. Use a different one from your Windows password.
  Every new phone needs it once; the QR code only contains the PC's address, so a photo of it is not enough.
- Each phone gets its own key. Tray → **Celulares e senha** lists paired phones, removes one (it is disconnected
  immediately) or changes the password.
- 5 wrong passwords lock that device out for 1 min, doubling with each further round (max 30 min).
  Across all devices, 20 failures in 10 min lock pairing for 10 min (already paired phones keep working).
- **Home network only**: the server refuses any address outside the local network, including public IPv6,
  even if the router lets it through. The firewall rule (**Liberar no firewall**) is also limited to the local subnet.
- `config.json` stores only hashes (bcrypt for the password, SHA-256 for device keys), never the secrets themselves.
- Hardened against malicious websites: the server only answers to IPs/localhost/the PC's name (blocks DNS
  rebinding) and only accepts commands from its own page.
- The management page only opens on the PC itself. Do not expose port 8765 to the internet.
- Plain Wi-Fi traffic is unencrypted HTTP: fine on a password-protected home Wi-Fi, avoid open/public networks.
  For encryption, use Tailscale (below).

## Encryption with Tailscale (optional)

[Tailscale](https://tailscale.com/download) (free for personal use) puts phone↔PC traffic in an encrypted
WireGuard tunnel, and also lets the remote work away from home.

1. Install Tailscale on the PC and on the phone, signed in to the same account.
2. Open the PC page (tray → **Conectar celular**): a **🔒 Tailscale** QR code appears; pair the phone with it.
   The phone's header then shows **Conectado · criptografado**.
3. Optional: PC page → **Segurança** → **Aceitar só pelo Tailscale** turns plain Wi-Fi access off entirely
   (it can only be turned on while Tailscale is running, and it drops unencrypted connections immediately).

A connection counts as "via Tailscale" only if it arrives on the PC's Tailscale adapter. The sender's
`100.x` address alone is never trusted, because ISPs reuse that range for carrier-grade NAT.
**Liberar no firewall** also adds a rule for Tailscale's address ranges.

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
For live UI reload: `cd web && pnpm dev` (with the server running). Tests: `cd server && go test ./...`.

Layout:

- `web/`: phone UI and the PC page (Vite + TypeScript + Tailwind v4). Builds into `server/webdist`.
- `server/`: Go server (HTTP + WebSocket). `platform_windows.go` has SendInput, power, tray and autostart;
  `auth.go` has pairing, lockouts and the network checks.

## Releases

Every push to `main` (except docs-only changes) runs the tests, builds both executables and publishes
a GitHub release tagged `v1.0.<run number>`. See `.github/workflows/release.yml`.
