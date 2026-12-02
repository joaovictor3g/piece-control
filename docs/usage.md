# Usage

The phone page has four tabs at the bottom and two buttons in the header: the keyboard and **Ajustes**
("Settings").

## Controle (Remote)

The TV-remote layout, made for watching videos and browsing from the couch.

| Control | Sends |
| --- | --- |
| D-pad and **OK** | Arrow keys and Enter (hold to repeat) |
| **Voltar** ("Back") | Esc |
| **Tela cheia** ("Fullscreen") | F (fullscreen in YouTube, Netflix and most players) |
| Play/pause, previous, next, mute | Windows media keys |
| Volume + / − | System volume (hold to repeat) |
| Scroll up / down | Mouse wheel (hold to repeat) |
| Alt+Tab | Switch windows |

## Touchpad

| Gesture | Action |
| --- | --- |
| Drag one finger | Move the cursor |
| Tap | Left click |
| Two-finger drag | Scroll |
| Two-finger tap | Right click |
| Press and hold, then drag | Drag (click and hold) |
| Strip on the right edge | One-finger scrolling |

Cursor speed, scroll speed and scroll direction are in **Ajustes**.

## Keyboard

The keyboard button in the header opens the phone keyboard on any tab.

- **Live typing**: what you type appears on the PC as you type it, accents and emoji included.
- **Special keys**: Esc, Tab, Del, the arrow keys, Backspace and Enter.
- **Sticky modifiers**: tap Ctrl, Alt, Shift or Win, then a key. For example, tap Ctrl, then T, for Ctrl+T.

## Apps

- **Search bar** (**Pesquisar ou digitar endereço**): type a search or a URL and it opens in the PC's default browser.
- **Shortcut tiles**: open websites, protocols (such as `spotify:`) or programs. Brand logos are picked
  automatically; see [Configuration](configuration.md#shortcuts) to add your own.
- **Navegador** ("Browser"): back, forward, reload, address bar, new/close/previous/next tab, zoom −/100%/+ and F11.
- **Janelas** ("Windows"): show desktop (Win+D), maximize, move the window to the other screen and close the
  window (Alt+F4).

## Energia (Power)

| Button | Action |
| --- | --- |
| **Desligar** ("Shut down") | Shuts down the PC (hold to confirm) |
| **Reiniciar** ("Restart") | Restarts the PC (hold to confirm) |
| **Suspender** ("Sleep") | Puts the PC to sleep (hold to confirm) |
| **Bloquear** ("Lock") | Locks the Windows session |
| **Apagar a tela** ("Screen off") | Turns the monitor off |
| **Timer de sono** ("Sleep timer") | Shuts down or sleeps the PC after 15 minutes to 2 hours |

The phone can't turn the PC on, since the server isn't running while the PC is off. Prefer **Suspender** over
shutting down, or use a Wake-on-LAN app.

## Ajustes (Phone settings)

Stored on the phone, per browser:

- **Velocidade do cursor**: cursor speed.
- **Velocidade da rolagem**: scroll speed.
- **Inverter rolagem**: invert scrolling.
- **Vibrar ao tocar**: vibrate on touch.
- **Esquecer este PC** ("Forget this PC"): deletes the phone's key and revokes it on the PC too.

## Tray menu

Right-click the tray icon:

| Item | What it does |
| --- | --- |
| **Conectar celular (QR code)** | Opens the PC page with the pairing QR code |
| **Iniciar com o Windows** | Start with Windows (on/off) |
| **Liberar no firewall** | Adds the firewall rules (asks for admin permission) |
| **Editar atalhos** | Opens `config.json` in Notepad to edit shortcuts |
| **Celulares e segurança** | Paired phones, failed attempts, password and Tailscale settings |
| **Ver log** | Opens the log file |
| **Sair** | Quits Piece Control |

Left-clicking the tray icon opens the PC page.

## PC page

The PC page opens in your browser from the tray. It can only be opened from the tray (it uses a one-time ticket),
so other programs and users on the PC can't change your settings. It has:

- **Pairing**: QR codes for Wi-Fi and Tailscale (HTTPS when available) and the pairing code.
- **Celulares** ("Phones"): paired phones with their last use, a button to remove each one, and recent failed
  pairing attempts.
- **Segurança** ("Security"): Tailscale/HTTPS status, **Aceitar só pelo Tailscale**, and changing the password
  (which disconnects every phone by default).
