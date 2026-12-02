# Installation

## Download

Get the executable for your PC from the [latest release](https://github.com/joaovictor3g/piece-control/releases/latest):

| File | For |
| --- | --- |
| `PieceControl.exe` | Most Windows PCs (Intel/AMD, x64) |
| `PieceControl-arm64.exe` | ARM PCs (Snapdragon / Copilot+ PCs) |
| `SHA256SUMS.txt` | Checksums for verifying the download |

To verify a download, run this in PowerShell and compare the result with `SHA256SUMS.txt`:

```powershell
Get-FileHash .\PieceControl.exe
```

## First run

Run the `.exe`. On the first launch:

1. **SmartScreen** may warn about an unknown publisher, because the executable isn't code-signed. Click
   **More info → Run anyway**.
2. **Safe install folder.** If the `.exe` isn't already in a protected folder, Piece Control offers to move
   itself to `%LOCALAPPDATA%\Programs\PieceControl`. Accept: other Windows users can't tamper with it there.
3. **Windows Firewall** asks about network access. Click **Allow**.
4. **Remote password.** A page opens in your browser asking you to create the password phones will use
   (at least 10 characters; common passwords are refused). Use one that differs from your Windows password;
   a short phrase works well.
5. **Start with Windows.** Piece Control registers itself to start at login. Turn this off from the tray
   menu (**Iniciar com o Windows**, "Start with Windows").

After that, Piece Control lives in the system tray. Left-click the icon to reopen the PC page; right-click it
for the menu.

## Pair a phone

1. On the PC page, a QR code is shown together with a short **pairing code**.
2. Scan the QR code with the phone camera. The phone page opens with the code already filled in. (Without the
   QR code, open the address shown on the PC page and type the code by hand.)
3. Enter the remote password.
4. In the phone browser, use **Add to Home Screen** for an app-like icon that opens in full screen.

A pairing code works once, expires after 10 minutes and allows 3 password tries. Each paired phone gets its own
key, so the password is never sent again after pairing. Manage paired phones from the tray menu: **Celulares e
segurança** ("Phones and security").

## Recommended: Tailscale + HTTPS

On plain Wi-Fi the connection is unencrypted HTTP. [Tailscale](https://tailscale.com/download) (free for
personal use) puts phone↔PC traffic in an encrypted WireGuard tunnel and also lets the remote work away from home.

1. Install Tailscale on the PC and on the phone, signed in to the same account.
2. In the [Tailscale admin console → DNS](https://login.tailscale.com/admin/dns), turn on **HTTPS Certificates**
   (MagicDNS must be on). Piece Control then gets a certificate for the PC's `*.ts.net` name and serves the remote
   over HTTPS on port **8766**.
3. Open the PC page. The **🔒 HTTPS** QR code is selected by default; pair the phone with it. The phone header
   then shows **Conectado · criptografado** ("Connected · encrypted").
4. Optional: on the PC page, **Segurança** ("Security") → **Aceitar só pelo Tailscale** ("Accept only through
   Tailscale") turns plain Wi-Fi access off entirely. You can only turn it on while Tailscale is running. Phones
   paired over Wi-Fi are removed and their sessions dropped.

Without HTTPS certificates, the Tailscale QR code uses plain HTTP inside the (already encrypted) tunnel.

> **Privacy note:** TLS certificates are public. Your PC's name and your tailnet name appear in
> [Certificate Transparency](https://certificate.transparency.dev/) logs.

## Updating

Download the new `.exe` and replace the old one in `%LOCALAPPDATA%\Programs\PieceControl` (quit Piece Control
from the tray first). Your password, paired phones and shortcuts are kept in `%APPDATA%\PieceControl`.

Settings from the app's previous name ("Controle Remoto") are migrated automatically.

## Uninstalling

1. Tray menu → uncheck **Iniciar com o Windows**, then **Sair** ("Quit").
2. Delete `%LOCALAPPDATA%\Programs\PieceControl` (the program) and `%APPDATA%\PieceControl` (settings, paired
   phones and logs).
3. Optional: remove the **Piece Control** rules from Windows Defender Firewall.
