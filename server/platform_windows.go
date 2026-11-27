//go:build windows

package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	procSendInput       = user32.NewProc("SendInput")
	procMapVirtualKeyW  = user32.NewProc("MapVirtualKeyW")
	procLockWorkStation = user32.NewProc("LockWorkStation")
	procPostMessageW    = user32.NewProc("PostMessageW")
	procMessageBoxW     = user32.NewProc("MessageBoxW")
	powrprof            = windows.NewLazySystemDLL("powrprof.dll")
	procSetSuspendState = powrprof.NewProc("SetSuspendState")
)

// ---------- SendInput structs (same layout as Win32 INPUT) ----------

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseeventfMove       = 0x0001
	mouseeventfLeftDown   = 0x0002
	mouseeventfLeftUp     = 0x0004
	mouseeventfRightDown  = 0x0008
	mouseeventfRightUp    = 0x0010
	mouseeventfMiddleDown = 0x0020
	mouseeventfMiddleUp   = 0x0040
	mouseeventfWheel      = 0x0800
	mouseeventfHWheel     = 0x1000

	keyeventfExtendedKey = 0x0001
	keyeventfKeyUp       = 0x0002
	keyeventfUnicode     = 0x0004
)

type mouseData struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type mouseInputT struct {
	Type uint32
	Mi   mouseData
}

type keybdData struct {
	Vk, Scan  uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type keybdInputT struct {
	Type uint32
	Ki   keybdData
	_    [8]byte // pads to the union's size (MOUSEINPUT is the largest member)
}

func init() {
	if unsafe.Sizeof(mouseInputT{}) != unsafe.Sizeof(keybdInputT{}) {
		panic("layout de INPUT inesperado")
	}
}

func sendMouse(dx, dy int32, data uint32, flags uint32) {
	in := mouseInputT{Type: inputMouse, Mi: mouseData{Dx: dx, Dy: dy, MouseData: data, Flags: flags}}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendKeys(ins []keybdInputT) {
	if len(ins) == 0 {
		return
	}
	procSendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
}

// ---------- Mouse ----------

func inputMove(dx, dy int) { sendMouse(int32(dx), int32(dy), 0, mouseeventfMove) }

func inputScroll(x, y int) {
	if y != 0 {
		sendMouse(0, 0, uint32(int32(y)), mouseeventfWheel)
	}
	if x != 0 {
		sendMouse(0, 0, uint32(int32(x)), mouseeventfHWheel)
	}
}

func inputButton(b string, down bool) {
	flags := map[string][2]uint32{
		"left":   {mouseeventfLeftDown, mouseeventfLeftUp},
		"right":  {mouseeventfRightDown, mouseeventfRightUp},
		"middle": {mouseeventfMiddleDown, mouseeventfMiddleUp},
	}[b]
	if flags[0] == 0 {
		return
	}
	if down {
		sendMouse(0, 0, 0, flags[0])
	} else {
		sendMouse(0, 0, 0, flags[1])
	}
}

// ---------- Keyboard ----------

var vkNames = map[string]uint16{
	"backspace": 0x08, "tab": 0x09, "enter": 0x0D, "esc": 0x1B, "space": 0x20,
	"pageup": 0x21, "pagedown": 0x22, "end": 0x23, "home": 0x24,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"printscreen": 0x2C, "insert": 0x2D, "delete": 0x2E,
	"win": 0x5B, "apps": 0x5D,
	"shift": 0xA0, "ctrl": 0xA2, "alt": 0xA4,
	"mute": 0xAD, "voldown": 0xAE, "volup": 0xAF,
	"next": 0xB0, "prev": 0xB1, "stop": 0xB2, "playpause": 0xB3,
	"plus": 0xBB, "minus": 0xBD,
}

// "Extended" keys need the flag, otherwise arrows/Home/End act as numpad keys.
var extendedVK = map[uint16]bool{
	0x21: true, 0x22: true, 0x23: true, 0x24: true, 0x25: true, 0x26: true, 0x27: true, 0x28: true,
	0x2C: true, 0x2D: true, 0x2E: true, 0x5B: true, 0x5D: true,
}

func vkFor(name string) (uint16, bool) {
	name = strings.ToLower(name)
	if vk, ok := vkNames[name]; ok {
		return vk, true
	}
	if len(name) == 1 {
		c := name[0]
		switch {
		case c >= 'a' && c <= 'z':
			return uint16(c - 'a' + 'A'), true
		case c >= '0' && c <= '9':
			return uint16(c), true
		}
	}
	var n int
	if _, err := fmt.Sscanf(name, "f%d", &n); err == nil && n >= 1 && n <= 24 {
		return uint16(0x70 + n - 1), true
	}
	return 0, false
}

func keyEvent(vk uint16, up bool) keybdInputT {
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), 0)
	var flags uint32
	if extendedVK[vk] {
		flags |= keyeventfExtendedKey
	}
	if up {
		flags |= keyeventfKeyUp
	}
	return keybdInputT{Type: inputKeyboard, Ki: keybdData{Vk: vk, Scan: uint16(scan), Flags: flags}}
}

// inputCombo presses keys in order and releases them in reverse (e.g. ctrl+shift+tab).
func inputCombo(keys []string) error {
	if len(keys) == 0 || len(keys) > 5 {
		return fmt.Errorf("atalho inválido")
	}
	vks := make([]uint16, len(keys))
	for i, k := range keys {
		vk, ok := vkFor(k)
		if !ok {
			return fmt.Errorf("tecla desconhecida: %s", k)
		}
		vks[i] = vk
	}
	ins := make([]keybdInputT, 0, len(vks)*2)
	for _, vk := range vks {
		ins = append(ins, keyEvent(vk, false))
	}
	for i := len(vks) - 1; i >= 0; i-- {
		ins = append(ins, keyEvent(vks[i], true))
	}
	sendKeys(ins)
	return nil
}

// inputText types any text (accents, emoji…) as Unicode, independent of the keyboard layout.
func inputText(s string) {
	var ins []keybdInputT
	for _, r := range s {
		switch r {
		case '\r':
			continue
		case '\n':
			ins = append(ins, keyEvent(0x0D, false), keyEvent(0x0D, true))
			continue
		case '\t':
			ins = append(ins, keyEvent(0x09, false), keyEvent(0x09, true))
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			ins = append(ins,
				keybdInputT{Type: inputKeyboard, Ki: keybdData{Scan: u, Flags: keyeventfUnicode}},
				keybdInputT{Type: inputKeyboard, Ki: keybdData{Scan: u, Flags: keyeventfUnicode | keyeventfKeyUp}},
			)
		}
	}
	sendKeys(ins)
}

// ---------- Power ----------

func runHidden(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.Run()
}

func powerAction(a string) error {
	switch a {
	case "shutdown":
		return runHidden("shutdown", "/s", "/t", "0")
	case "restart":
		return runHidden("shutdown", "/r", "/t", "0")
	case "sleep", "hibernate":
		hibernate := uintptr(0)
		if a == "hibernate" {
			hibernate = 1
		}
		if r, _, err := procSetSuspendState.Call(hibernate, 0, 0); r == 0 {
			return err
		}
	case "lock":
		if r, _, err := procLockWorkStation.Call(); r == 0 {
			return err
		}
	case "monitoroff":
		const hwndBroadcast, wmSysCommand, scMonitorPower = 0xFFFF, 0x0112, 0xF170
		procPostMessageW.Call(hwndBroadcast, wmSysCommand, scMonitorPower, 2)
	default:
		return fmt.Errorf("ação desconhecida: %s", a)
	}
	return nil
}

// ---------- Opening sites and programs ----------

func shellExecute(verb, file, args string, show int32) error {
	var argsPtr *uint16
	if args != "" {
		argsPtr, _ = windows.UTF16PtrFromString(args)
	}
	verbPtr, _ := windows.UTF16PtrFromString(verb)
	filePtr, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verbPtr, filePtr, argsPtr, nil, show)
}

func openTarget(target, args string) error {
	return shellExecute("open", target, args, windows.SW_SHOWNORMAL)
}

// ---------- Autostart (HKCU\...\Run, no admin rights needed) ----------

const (
	runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue   = "ControleRemoto"
)

func exePath() string {
	p, _ := os.Executable()
	return p
}

func autostartValue() (string, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	return v, err == nil
}

func setAutostart(on bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.SetStringValue(runValue, `"`+exePath()+`"`)
	}
	return k.DeleteValue(runValue)
}

func onFirstRun() {
	if err := setAutostart(true); err != nil {
		log.Printf("autostart: %v", err)
	}
}

// ---------- Firewall ----------

func allowFirewall() error {
	exe := exePath()
	// Home Wi-Fi: private networks, local subnet only.
	cmd := fmt.Sprintf(`/c netsh advfirewall firewall delete rule name="Controle Remoto" >nul`+
		` & netsh advfirewall firewall delete rule name="Controle Remoto (Tailscale)" >nul`+
		` & netsh advfirewall firewall add rule name="Controle Remoto" dir=in action=allow program="%s" enable=yes profile=private,domain remoteip=localsubnet`,
		exe)
	// Tailscale: only on the PC's Tailscale address (localip), only from Tailscale addresses.
	// Its adapter may be classified as a public network, hence profile=any.
	var tsIPs []string
	for _, ip := range currentNet().tsIPs {
		tsIPs = append(tsIPs, ip.String())
	}
	if len(tsIPs) > 0 {
		cmd += fmt.Sprintf(` & netsh advfirewall firewall add rule name="Controle Remoto (Tailscale)" dir=in action=allow program="%s" enable=yes profile=any localip=%s remoteip=100.64.0.0/10,fd7a:115c:a1e0::/48`,
			exe, strings.Join(tsIPs, ","))
	}
	return shellExecute("runas", "cmd.exe", cmd, windows.SW_HIDE) // "runas" = asks for admin rights
}

// ---------- System tray ----------

func runUI(app *App) {
	// If the .exe was moved, update the autostart path
	if v, ok := autostartValue(); ok && !strings.Contains(strings.ToLower(v), strings.ToLower(exePath())) {
		setAutostart(true)
	}
	systray.Run(func() { onTrayReady(app) }, func() {})
}

func onTrayReady(app *App) {
	systray.SetIcon(iconICO())
	systray.SetTooltip(fmt.Sprintf("Controle Remoto %s — porta %d", version, app.Cfg.Port))
	openPair := func() { openTarget(app.PairURL, "") }
	systray.SetOnTapped(openPair) // left click shows the QR page; right click opens the menu

	mPair := systray.AddMenuItem("Conectar celular (QR code)", "Mostra o QR code para escanear com o celular")
	systray.AddSeparator()
	_, autoOn := autostartValue()
	mAuto := systray.AddMenuItemCheckbox("Iniciar com o Windows", "", autoOn)
	mFirewall := systray.AddMenuItem("Liberar no firewall", "Permite o celular conectar (pede permissão de administrador)")
	mConfig := systray.AddMenuItem("Editar atalhos", "Abre o config.json no Bloco de Notas")
	mDevices := systray.AddMenuItem("Celulares e senha", "Ver/remover celulares pareados e trocar a senha")
	mLog := systray.AddMenuItem("Ver log", "")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Sair", "")

	go func() {
		for {
			select {
			case <-mPair.ClickedCh:
				openPair()
			case <-mAuto.ClickedCh:
				on := !mAuto.Checked()
				if err := setAutostart(on); err != nil {
					messageBox("Não consegui alterar o início automático:\n"+err.Error(), true)
				} else if on {
					mAuto.Check()
				} else {
					mAuto.Uncheck()
				}
			case <-mFirewall.ClickedCh:
				if err := allowFirewall(); err != nil {
					log.Printf("firewall: %v", err)
				}
			case <-mConfig.ClickedCh:
				shellExecute("open", "notepad.exe", `"`+configPath()+`"`, windows.SW_SHOWNORMAL)
			case <-mDevices.ClickedCh:
				openTarget(app.PairURL+"#devices", "")
			case <-mLog.ClickedCh:
				shellExecute("open", "notepad.exe", `"`+logPath()+`"`, windows.SW_SHOWNORMAL)
			case <-mQuit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}

// ---------- Logging and errors (the .exe has no console window) ----------

func logPath() string { return filepath.Join(configDir(), "controle-remoto.log") }

func setupLogging() {
	os.MkdirAll(configDir(), 0o700)
	w := &rotatingLog{path: logPath(), max: 1 << 20}
	if err := w.open(); err != nil {
		log.SetOutput(io.Discard)
		return
	}
	log.SetOutput(w)
	log.SetFlags(log.LstdFlags)
}

// rotatingLog keeps the log under ~2 MB while the app runs: at 1 MB the file becomes
// controle-remoto.log.1 (replacing the previous one) and a new file starts.
type rotatingLog struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

func (l *rotatingLog) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	st, _ := f.Stat()
	l.f, l.size = f, st.Size()
	return nil
}

func (l *rotatingLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size+int64(len(p)) > l.max {
		l.f.Close()
		os.Remove(l.path + ".1")
		os.Rename(l.path, l.path+".1")
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

func messageBox(msg string, isError bool) {
	title, _ := windows.UTF16PtrFromString("Controle Remoto")
	text, _ := windows.UTF16PtrFromString(msg)
	flags := uintptr(0x40) // MB_ICONINFORMATION
	if isError {
		flags = 0x10 // MB_ICONERROR
	}
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), flags)
}

func fatal(msg string) {
	log.Print(msg)
	messageBox(msg, true)
	os.Exit(1)
}
