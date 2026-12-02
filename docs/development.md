# Development

## Requirements

- [Go](https://go.dev/dl/) 1.26 or newer
- [Node.js](https://nodejs.org/) 24 and [pnpm](https://pnpm.io/) 10

The Windows executables can be built from any OS. Actually controlling the PC only works on Windows.

## Build

```sh
./build.sh                  # → dist/PieceControl.exe and dist/PieceControl-arm64.exe
VERSION=v1.2.3 ./build.sh   # embeds a version (shown in the tray tooltip and on the PC page)
```

`build.sh` builds the web UI into `server/webdist`, generates the `.exe` icon resources, then cross-compiles both
Windows executables with the UI embedded.

## Run locally

On macOS and Linux the server runs in **simulation mode**: actions are logged instead of controlling the computer,
which is enough to work on the UI and the server logic.

```sh
cd web && pnpm install && pnpm build   # the server embeds web/ from server/webdist
cd ../server && go run . -pair         # serves on :8765 and opens the pairing page
```

For live UI reload, keep the server running and start Vite:

```sh
cd web && pnpm dev           # http://127.0.0.1:5173, proxies /api and /ws to :8765
pnpm dev --host              # expose it to try from a phone (don't leave it running: the proxy makes
                             # every request look like it comes from 127.0.0.1)
```

## Tests and checks

```sh
cd server
go vet ./... && GOOS=windows go vet ./...
go test -race ./...
govulncheck ./... && GOOS=windows govulncheck ./...

cd ../web
pnpm build          # also type-checks (tsc --noEmit)
pnpm audit --prod
```

CI runs all of these on every push to `main`.

## Project layout

```
server/                    Go server and Windows integration
  main.go                  entry point: config, listeners (HTTP :8765, HTTPS :8766), tray
  server.go                HTTP routes, WebSocket session, command dispatch
  auth.go                  network checks, PC-page protection, passwords, device auth, rate limits
  pairing.go               pairing codes and one-time launch tickets
  config.go                config.json model, defaults and migration
  tailscale.go             Tailscale detection and HTTPS certificates
  netinfo.go               network adapters and addresses
  connlimit.go             per-address and total connection caps
  icon.go                  tray and .exe icon
  platform_windows.go      SendInput, power, tray menu, autostart, firewall, safe install location
  platform_other.go        simulation mode for macOS/Linux
web/                       phone UI and PC page (Vite + TypeScript + Tailwind CSS v4)
  index.html, src/main.ts  phone remote
  pair.html, src/pair.ts   PC page (pairing, phones, security)
  src/identity.ts          device key pair (WebCrypto P-256 / Ed25519) and challenge signing
  src/conn.ts              WebSocket connection and reconnects
  src/touchpad.ts          touchpad gestures
  src/keyboard.ts          live typing and sticky modifiers
  src/brands.ts            brand logos for shortcut tiles
build.sh                   builds the Windows executables
.github/workflows/         CI and releases
```

## Architecture

```
 Phone browser                                  Windows PC
┌──────────────────────┐    HTTP :8765        ┌──────────────────────────────┐
│ phone page (web/)    │ ── or HTTPS :8766 ──▶│ PieceControl.exe (Go)        │
│  · device key pair   │    over Tailscale    │  · embedded web UI           │
│  · WebSocket client  │ ◀──── /ws ─────────▶ │  · auth + network checks     │
└──────────────────────┘                      │  · SendInput / power / shell │
                                              │  · tray menu                 │
 PC browser (localhost)                       │                              │
┌──────────────────────┐   one-time ticket    │                              │
│ PC page (pair.html)  │ ── + per-launch key ▶│  · admin API (/api/admin…)   │
└──────────────────────┘                      └──────────────────────────────┘
```

### Pairing

1. The PC page asks the server for a pairing code and shows it in a QR code (`/api/pair/code`, `/api/pair/qr`).
2. The phone generates a key pair and sends the public key with the code and password to
   `POST /api/devices/pair`.
3. The server checks the code, then the password (bcrypt), and stores the public key with the network path
   (`lan` or `tailscale`) in `config.json`.

### Session

1. The phone opens `/ws`. The server sends `{"t":"challenge","nonce":…}`.
2. The phone replies `{"t":"auth","id":…,"sig":…}`, signing the nonce with its private key.
3. After verification, the phone sends commands as small JSON messages with short field names (the touchpad sends
   dozens per second):

| `t` | Meaning | Fields |
| --- | --- | --- |
| `move` | Move the cursor | `x`, `y` (delta) |
| `scroll` | Scroll | `x`, `y` |
| `btn` | Mouse button down/up | `b` (button), `d` (down) |
| `click` | Click | `b` |
| `text` | Type text | `s` |
| `key` | Press a named key | `k` (string), `n` (repeat count, max 500) |
| `combo` | Key combination | `k` (array, e.g. `["ctrl","t"]`) |
| `open` | Open an `http(s)` URL in the default browser | `s` |
| `app` | Open a configured shortcut | `n` (index) |
| `power` | Power action | `a` (`shutdown`, `restart`, `sleep`, `lock`, `monitoroff`) |
| `timer` | Sleep timer | `a`, `n` |
| `ping` | Keep-alive (answered with `pong`) | |
| `forget` | Revoke this phone's key (**Esquecer este PC**) | |

The source of truth for message handling is `Server.handle` in [`server/server.go`](../server/server.go).

### Configuration on disk

`config.json` is the source of truth: the server re-reads it when it changes, so edits (such as removing a phone)
apply to open sessions immediately. See [Configuration](configuration.md).

## Releases

Every push to `main` (except docs-only changes) runs the tests and vulnerability scans, builds both executables and
publishes a GitHub release tagged `v1.0.<run number>` with `SHA256SUMS.txt`. See
[`.github/workflows/release.yml`](../.github/workflows/release.yml).
