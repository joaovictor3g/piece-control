# Troubleshooting

## The phone can't connect

- Tray → **Liberar no firewall** ("Allow through firewall") and accept the admin prompt.
- In Windows **Settings → Network & internet**, set your Wi-Fi/Ethernet network to **Private**. Public networks
  are blocked by the firewall rule.
- Make sure the phone is on the same network as the PC, not on mobile data or a guest network.
- VPNs, virtual machines and WSL are refused on purpose: connections must come from the home network or Tailscale.
  See [network rules](security.md#network-rules).
- If **Aceitar só pelo Tailscale** is on, plain Wi-Fi is refused; connect through Tailscale.

## No Tailscale QR code

Tailscale must be running and signed in on the PC. For HTTPS, turn on **HTTPS Certificates** in the Tailscale
admin console; the **Segurança** section of the PC page shows the current status.

## "Port is in use" on startup

Another program (or Piece Control running for another Windows user) is using port 8765. Change `port` in
`config.json`; see [Configuration](configuration.md#port).

## The phone was disconnected or asks to pair again

- The password was changed (this disconnects every phone by default).
- The phone was removed on the PC page or from `config.json`.
- The phone wasn't used for 90 days.
- The browser's site data was cleared, which deletes the phone's key.
- The phone was paired over Wi-Fi and is now connecting over Tailscale, or the other way around. Keys only work
  on the path they were paired on.

## Too many attempts

After 5 wrong passwords from a phone, it's locked for a while (doubling each time, up to 30 minutes). Failed
attempts are listed on the PC page under **Celulares**.

## Can't control an admin window

Windows blocks regular programs from sending input to elevated windows (Task Manager, installers, UAC prompts).
This is a Windows security boundary, not a bug.

## Turning the PC on from the phone

Not possible: the server isn't running while the PC is off. Use **Suspender** (sleep) instead of shutting down,
or a Wake-on-LAN app.

## Logs

Tray → **Ver log** opens `%APPDATA%\PieceControl\piece-control.log`. Include the relevant lines when you
[open an issue](https://github.com/joaovictor3g/piece-control/issues/new), after removing anything you consider private.
