# Configuration

Settings live in `%APPDATA%\PieceControl\config.json`, readable only by your Windows user. Most of it is managed
from the PC page; the parts meant for hand-editing are the shortcuts and the port.

Changes are picked up as soon as the file is saved: reload the page on the phone, no restart needed (except for
the port).

## Shortcuts

Tray → **Editar atalhos** opens the file in Notepad. Each entry in `shortcuts` becomes a tile in the phone's
**Apps** tab:

```json
{
  "shortcuts": [
    { "name": "YouTube", "target": "https://www.youtube.com" },
    { "name": "Spotify", "target": "spotify:" },
    { "name": "Steam", "target": "steam://open/bigpicture", "icon": "steam" },
    { "name": "VLC", "target": "C:\\Program Files\\VideoLAN\\VLC\\vlc.exe", "args": "--fullscreen" }
  ]
}
```

| Field | Required | Description |
| --- | --- | --- |
| `name` | yes | Label shown on the tile |
| `target` | yes | A website (`https://…`), a protocol (`spotify:`, `steam://…`) or a program (`notepad.exe`, `C:\\…\\app.exe`) |
| `args` | no | Command-line arguments, for programs |
| `icon` | no | Forces a brand logo (see below) |

Backslashes in Windows paths must be doubled (`\\`) because the file is JSON.

### Brand icons

The logo is picked from the `target`. To force one, set `icon` to one of:

`youtube`, `youtubemusic`, `netflix`, `primevideo`, `disneyplus`, `max`, `hbomax`, `globoplay`, `crunchyroll`,
`paramountplus`, `appletv`, `applemusic`, `spotify`, `deezer`, `mubi`, `twitch`, `kick`, `plex`, `jellyfin`,
`stremio`, `kodi`, `vlc`, `tiktok`, `instagram`, `x`, `reddit`, `whatsapp`, `discord`, `steam`, `chrome`,
`firefox`, `explorer`

The full list, with the URL patterns that select each logo, is in [`web/src/brands.ts`](../web/src/brands.ts).
Shortcuts without a matching brand get a generic globe (websites) or window (programs) icon.

### Defaults

A fresh install comes with YouTube, Netflix, Prime Video, Disney+, Max, Globoplay, Twitch, Spotify and File
Explorer. Delete the `shortcuts` key entirely to restore them.

## Port

```json
{ "port": 8765 }
```

The phone page is served on `port` (default **8765**), and HTTPS over Tailscale on `port + 1` (**8766**).
Change it if another program uses the port, then restart Piece Control, run tray → **Liberar no firewall**
again and pair your phones again.

## Other fields

These are managed by the app; don't edit them by hand unless you know why.

| Field | Meaning |
| --- | --- |
| `passwordHash` | bcrypt hash of the remote password |
| `passwordPolicy` | Version of the password rules it was created under |
| `tailscaleOnly` | **Aceitar só pelo Tailscale** is on |
| `moveDeclined` | You declined moving the `.exe` to the safe folder |
| `devices` | Paired phones: name, public key, the path it was paired on (`lan` or `tailscale`) and last use |

Deleting an entry from `devices` unpairs that phone immediately, including any open session. To reset
everything (password and phones), quit Piece Control and delete `config.json`.

## Files

| Path | Contents |
| --- | --- |
| `%APPDATA%\PieceControl\config.json` | Settings, shortcuts and paired phones |
| `%APPDATA%\PieceControl\piece-control.log` | Log, rotated at 1 MB |
| `%LOCALAPPDATA%\Programs\PieceControl\` | The program, when installed in the safe folder |

## Command-line flags

| Flag | Description |
| --- | --- |
| `-pair` | Open the pairing (QR code) page on startup |
| `-write-icon <path>` | Write the `.ico` icon and exit (used by the build) |
