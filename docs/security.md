# Security model

Piece Control can type, click and shut down your PC, so it is built to resist other people on your network and
other programs on your PC. This page describes what it protects against, how, and where its limits are. To report
a vulnerability, see [SECURITY.md](../SECURITY.md).

## Threat model

| Attacker | Protected? |
| --- | --- |
| Someone on your Wi-Fi who doesn't know the password | Yes: they need the password **and** a fresh code shown on the PC screen |
| Someone on your Wi-Fi who learned the password | Yes, without a fresh pairing code from the PC screen |
| Someone who can read or tamper with Wi-Fi traffic | Only with [Tailscale + HTTPS](installation.md#recommended-tailscale--https) |
| The internet, VPN peers, VMs/WSL | Yes: refused even if the router forwards the port |
| A malicious website open in a browser on your network | Yes: Host and Origin checks, strict CSP |
| Other programs or Windows users on the PC | Yes, for settings: the PC page needs a per-launch key only the tray can hand out |
| Malware running as your Windows user | No: it can already control your PC directly |

On plain Wi-Fi the connection is unencrypted HTTP. The measures below limit what an attacker on your network can
do, but only Tailscale protects against someone who can read or modify Wi-Fi traffic.

## Pairing

- **Two factors**: pairing needs the remote password **and** a single-use code shown on the PC (inside the QR
  code, or typed by hand). A password captured on the network is useless without a fresh code from the screen.
- A code works once, expires after 10 minutes and allows 3 password tries. Without a valid code, no password is
  checked at all.
- **Password rules**: at least 10 characters; common passwords, decorated common words (`Senha2026#`) and trivial
  patterns are refused. It's stored as a bcrypt hash. Changing it requires the current one and, by default,
  disconnects every phone.

## Device keys

- **Phones never send a reusable secret.** At pairing, each phone makes a key pair and the PC stores only the
  public key. Every connection signs a fresh random challenge from the server.
- **Over HTTPS** the private key is a non-extractable WebCrypto P-256 key in IndexedDB, so not even an injected
  script can copy it. **Over plain HTTP** (where WebCrypto isn't available) it's an Ed25519 key in browser storage.
- A key only works over the path it was paired on (Wi-Fi or Tailscale).
- Phones unused for 90 days are forgotten.
- **Esquecer este PC** on the phone revokes its key on the PC too.
- Edits to `config.json` (for example deleting a phone) take effect immediately, including for open sessions.

## Brute-force limits

- Every attempt is counted before anything is checked, and only one password check runs at a time.
- 5 attempts per device, then a lock that doubles each time (up to 30 minutes); 20 attempts per 10 minutes overall.
- The PC page's own password check has a separate limit, so someone on the network can't lock you out of changing
  the password.
- Refused attempts are listed on the PC page (**Celulares**).

## Network rules

- A connection must arrive on a real Ethernet or Wi-Fi adapter (checked with Windows' adapter type, not just its
  name) from a private address inside that adapter's subnet.
- VPNs, VMs/WSL, the internet and public IPv6 addresses are refused, even if the router lets them through.
  **Don't port-forward 8765 on your router.**
- Tailscale traffic is accepted from Tailscale's address ranges on the Tailscale adapter. With **Aceitar só pelo
  Tailscale** on, plain Wi-Fi is refused, and traffic relayed by port forwarders on the PC is refused too.
- The firewall rules added by the app only allow the local subnet on Private/Domain networks, plus the Tailscale
  ranges.

## The PC page

- The tray opens it with a one-time ticket, which the page trades for a per-launch key kept only in that browser
  tab, so the key never sits in browser history.
- Without that key the page refuses to work: other Windows users, other programs and port forwarders can't change
  the password or the phone list. It only answers on `localhost`.
- A second launch of the app only trusts a running instance that proves it knows this user's key.

## Browser attacks

- **DNS rebinding**: unknown `Host` names are refused.
- **Cross-site requests and WebSockets**: `Origin` is checked.
- **Clickjacking**: `X-Frame-Options` and CSP `frame-ancestors`.
- **XSS**: strict Content Security Policy; names are shown as plain text; invisible and bidirectional characters are
  stripped from phone names.

## Robustness

Connection caps per address and overall, request timeouts, size limits, a log that rotates at 1 MB, rate-limited
log lines for unauthenticated traffic, and a `config.json` readable only by your Windows user.

## Release integrity

- Releases are built in GitHub Actions with the latest Go patch release.
- Tests, `govulncheck` and `pnpm audit` must pass before anything is built.
- The build job has read-only access and no stored credentials; only a small job that runs no project code can
  publish releases.
- Actions are pinned to commit SHAs, and Dependabot proposes updates weekly.
- Each release has `SHA256SUMS.txt`.
- The `.exe` is **not code-signed**, so Windows shows "unknown publisher".

## Privacy

Piece Control has no telemetry, accounts or cloud service. Everything stays between your phone and your PC. With
Tailscale HTTPS, your PC's name and tailnet name appear in public Certificate Transparency logs.
