package app

import (
	"github.com/Capellaf/gmkeep-client/internal/i18n"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 UI: a message box, a small window for the pairing code and the tray
// icon with "Parar leitura". Plain user32/shell32 calls, no extra dependency.

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassEx   = user32.NewProc("RegisterClassExW")
	procCreateWindowEx    = user32.NewProc("CreateWindowExW")
	procDefWindowProc     = user32.NewProc("DefWindowProcW")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procGetMessage        = user32.NewProc("GetMessageW")
	procTranslateMessage  = user32.NewProc("TranslateMessage")
	procDispatchMessage   = user32.NewProc("DispatchMessageW")
	procIsDialogMessage   = user32.NewProc("IsDialogMessageW")
	procPostQuitMessage   = user32.NewProc("PostQuitMessage")
	procPostMessage       = user32.NewProc("PostMessageW")
	procSendMessage       = user32.NewProc("SendMessageW")
	procGetWindowText     = user32.NewProc("GetWindowTextW")
	procMessageBox        = user32.NewProc("MessageBoxW")
	procLoadIcon          = user32.NewProc("LoadIconW")
	procLoadCursor        = user32.NewProc("LoadCursorW")
	procShowWindow        = user32.NewProc("ShowWindow")
	procSetForeground     = user32.NewProc("SetForegroundWindow")
	procSetFocus          = user32.NewProc("SetFocus")
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procCreatePopupMenu   = user32.NewProc("CreatePopupMenu")
	procAppendMenu        = user32.NewProc("AppendMenuW")
	procTrackPopupMenu    = user32.NewProc("TrackPopupMenu")
	procDestroyMenu       = user32.NewProc("DestroyMenu")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procShellNotifyIcon   = shell32.NewProc("Shell_NotifyIconW")
	procGetStockObject    = gdi32.NewProc("GetStockObject")
	procGetModuleHandle   = kernel32.NewProc("GetModuleHandleW")
	procGetSysColorBrush  = user32.NewProc("GetSysColorBrush")
	procSetProcessDPIAwre = user32.NewProc("SetProcessDPIAware")
)

const (
	wmNull     = 0x0000
	wmDestroy  = 0x0002
	wmClose    = 0x0010
	wmSetFont  = 0x0030
	wmCommand  = 0x0111
	wmLBtnUp   = 0x0202
	wmRBtnUp   = 0x0205
	wmApp      = 0x8000
	wmTrayIcon = wmApp + 1
	// ninBalloonUserClick (NIN_BALLOONUSERCLICK, WM_USER+5) comes in lParam of
	// the tray callback when the player clicks the balloon.
	ninBalloonUserClick = 0x0405
	wmSetTip            = wmApp + 2
	wmNotify            = wmApp + 3
	wmAddIcon           = wmApp + 4

	wsCaption   = 0x00C00000
	wsSysMenu   = 0x00080000
	wsVisible   = 0x10000000
	wsChild     = 0x40000000
	wsTabStop   = 0x00010000
	wsExClient  = 0x00000200
	wsExTopmost = 0x00000008
	esCenter    = 0x0001
	esNumber    = 0x2000
	bsDefPush   = 0x0001
	emLimitText = 0x00C5
	swShow      = 5

	idOK     = 1
	idCancel = 2
	idHelp   = 3
	idStop   = 100

	mbIconError = 0x10
	mbIconInfo  = 0x40
	mbTopmost   = 0x40000
	mbSetFore   = 0x10000

	nimAdd     = 0
	nimModify  = 1
	nimDelete  = 2
	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4
	nifInfo    = 0x10
	niifInfo   = 0x1

	mfString      = 0x0
	mfGrayed      = 0x1
	tpmRightBtn   = 0x2
	tpmReturnCmd  = 0x100
	idiApp        = 32512
	idcArrow      = 32512
	colorBtnFace  = 15
	defaultGUI    = 17
	smCxScreen    = 0
	smCyScreen    = 1
	windowTitle   = "GMKeep"
	pairClassName = "GMKeepPairWindow"
	trayClassName = "GMKeepTrayWindow"
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type point struct{ X, Y int32 }

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUIDItem        windows.GUID
	BalloonIcon     uintptr
}

// handler handles one window's messages; done=false falls back to DefWindowProc.
type handler func(hwnd uintptr, msg uint32, w, l uintptr) (result uintptr, done bool)

var (
	handlers   sync.Map // hwnd -> handler
	classes    sync.Map // class name -> struct{}
	procOnce   sync.Once
	wndProcPtr uintptr
)

func wndProc(hwnd, msg, w, l uintptr) uintptr {
	if h, ok := handlers.Load(hwnd); ok {
		if r, done := h.(handler)(hwnd, uint32(msg), w, l); done {
			return r
		}
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, w, l)
	return r
}

func utf16(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

func instance() uintptr {
	h, _, _ := procGetModuleHandle.Call(0)
	return h
}

func registerClass(name string) error {
	procOnce.Do(func() {
		procSetProcessDPIAwre.Call()
		wndProcPtr = windows.NewCallback(wndProc)
	})
	if _, ok := classes.Load(name); ok {
		return nil
	}
	icon := appIcon()
	cursor, _, _ := procLoadCursor.Call(0, idcArrow)
	brush, _, _ := procGetSysColorBrush.Call(colorBtnFace)
	wc := wndClassEx{
		WndProc:    wndProcPtr,
		Instance:   instance(),
		Icon:       icon,
		Cursor:     cursor,
		Background: brush,
		ClassName:  utf16(name),
		IconSm:     icon,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return err
	}
	classes.Store(name, struct{}{})
	return nil
}

// appIcon is the GMKeep logo embedded by go-winres (icon group "APP", winres/winres.json); a build without the
// resources (go build without go-winres) falls back to the Windows default icon.
func appIcon() uintptr {
	if icon, _, _ := procLoadIcon.Call(instance(), uintptr(unsafe.Pointer(utf16("APP")))); icon != 0 {
		return icon
	}
	icon, _, _ := procLoadIcon.Call(0, idiApp)
	return icon
}

func createWindow(exStyle uint32, class, title string, style uint32, x, y, w, h int32, parent, id uintptr) (uintptr, error) {
	hwnd, _, err := procCreateWindowEx.Call(uintptr(exStyle), uintptr(unsafe.Pointer(utf16(class))), uintptr(unsafe.Pointer(utf16(title))),
		uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h), parent, id, instance(), 0)
	if hwnd == 0 {
		return 0, err
	}
	return hwnd, nil
}

// messageLoop pumps the thread's messages until PostQuitMessage.
func messageLoop(dialog uintptr) {
	var m winMsg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if dialog != 0 {
			if r, _, _ := procIsDialogMessage.Call(dialog, uintptr(unsafe.Pointer(&m))); r != 0 {
				continue
			}
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// NewUI returns the Windows UI.
func NewUI() UI { return winUI{} }

type winUI struct{}

func messageBox(text string, flags uintptr) {
	procMessageBox.Call(0, uintptr(unsafe.Pointer(utf16(text))), uintptr(unsafe.Pointer(utf16(windowTitle))), flags|mbTopmost|mbSetFore)
}

func (winUI) Info(msg string)  { messageBox(msg, mbIconInfo) }
func (winUI) Error(msg string) { messageBox(msg, mbIconError) }

// AskPairCode shows the pairing window and waits for the user.
func (winUI) AskPairCode(prompt, helpURL string) (string, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := registerClass(pairClassName); err != nil {
		return "", false
	}
	const w, h = 440, 250
	sx, _, _ := procGetSystemMetrics.Call(smCxScreen)
	sy, _, _ := procGetSystemMetrics.Call(smCyScreen)
	hwnd, err := createWindow(wsExTopmost, pairClassName, i18n.T("pairTitle"), wsCaption|wsSysMenu,
		int32(sx)/2-w/2, int32(sy)/2-h/2, w, h, 0, 0)
	if err != nil {
		return "", false
	}
	font, _, _ := procGetStockObject.Call(defaultGUI)
	child := func(ex uint32, class, text string, style uint32, x, y, cw, ch int32, id uintptr) uintptr {
		c, _ := createWindow(ex, class, text, wsChild|wsVisible|style, x, y, cw, ch, hwnd, id)
		procSendMessage.Call(c, wmSetFont, font, 1)
		return c
	}
	child(0, "STATIC", prompt, 0, 16, 14, 400, 84, 0)
	edit := child(wsExClient, "EDIT", "", wsTabStop|esCenter|esNumber, 160, 106, 110, 26, 10)
	procSendMessage.Call(edit, emLimitText, 6, 0)
	child(0, "BUTTON", i18n.T("openMyPCs"), wsTabStop, 16, 156, 130, 30, idHelp)
	child(0, "BUTTON", i18n.T("connect"), wsTabStop|bsDefPush, 210, 156, 96, 30, idOK)
	child(0, "BUTTON", i18n.T("cancel"), wsTabStop, 314, 156, 96, 30, idCancel)

	var code string
	var ok bool
	handlers.Store(hwnd, handler(func(hwnd uintptr, msg uint32, wp, _ uintptr) (uintptr, bool) {
		switch msg {
		case wmCommand:
			switch wp & 0xffff {
			case idOK:
				buf := make([]uint16, 16)
				procGetWindowText.Call(edit, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
				code, ok = windows.UTF16ToString(buf), true
				procDestroyWindow.Call(hwnd)
				return 0, true
			case idCancel:
				procDestroyWindow.Call(hwnd)
				return 0, true
			case idHelp:
				// Opens "Meus PCs" in the default browser; the window stays open for the code.
				_ = windows.ShellExecute(0, utf16("open"), utf16(helpURL), nil, nil, windows.SW_SHOWNORMAL)
				procSetFocus.Call(edit)
				return 0, true
			}
		case wmClose:
			procDestroyWindow.Call(hwnd)
			return 0, true
		case wmDestroy:
			handlers.Delete(hwnd)
			procPostQuitMessage.Call(0)
			return 0, true
		}
		return 0, false
	}))
	procShowWindow.Call(hwnd, swShow)
	procSetForeground.Call(hwnd)
	procSetFocus.Call(edit)
	messageLoop(hwnd)
	return code, ok
}

type winTray struct {
	hwnd      uintptr
	label     string // the one menu item; "" is "Parar leitura"
	mu        sync.Mutex
	tip       string
	stopped   bool
	infoTitle string
	info      string
	infoURL   string // opened when the balloon is clicked; "" for none
	added     atomic.Bool
	done      chan struct{}
}

// trayRetryEvery: how often a missing tray icon is tried again. The logon task
// of the guild watch can start before the Windows taskbar exists.
const trayRetryEvery = 2 * time.Second

// add puts the icon in the taskbar and shows the notification that waited for
// it. Shell_NotifyIcon can time out after adding the icon: a modify that works
// means it is there. Runs on the window's thread.
func (t *winTray) add() bool {
	if t.added.Load() {
		return true
	}
	if !t.notify(nimAdd) && !t.notify(nimModify) {
		return false
	}
	t.added.Store(true)
	t.mu.Lock()
	pending := t.info != ""
	t.mu.Unlock()
	if pending {
		t.balloon()
	}
	return true
}

// retryAdd asks the window to add the icon until it is there or the tray closes.
func (t *winTray) retryAdd() {
	tick := time.NewTicker(trayRetryEvery)
	defer tick.Stop()
	for !t.added.Load() {
		select {
		case <-t.done:
			return
		case <-tick.C:
			procPostMessage.Call(t.hwnd, wmAddIcon, 0, 0)
		}
	}
}

// StartTray shows the tray icon of a reading on its own UI thread.
func (winUI) StartTray(tip string, onStop func()) (Tray, error) {
	return startTray(tip, "", onStop)
}

// StartIdleTray shows the tray icon of the start with Windows, whose menu
// only has "Sair".
func (winUI) StartIdleTray(tip string, onExit func()) (Tray, error) {
	return startTray(tip, i18n.T("trayExit"), onExit)
}

func startTray(tip, label string, onStop func()) (Tray, error) {
	t := &winTray{tip: tip, label: label, done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer close(t.done)
		if err := registerClass(trayClassName); err != nil {
			ready <- err
			return
		}
		hwnd, err := createWindow(0, trayClassName, windowTitle, 0, 0, 0, 0, 0, 0, 0)
		if err != nil {
			ready <- err
			return
		}
		t.hwnd = hwnd
		handlers.Store(hwnd, handler(func(hwnd uintptr, msg uint32, _, l uintptr) (uintptr, bool) {
			switch msg {
			case wmTrayIcon:
				if l == ninBalloonUserClick {
					t.mu.Lock()
					link := t.infoURL
					t.mu.Unlock()
					if link != "" {
						_ = windows.ShellExecute(0, utf16("open"), utf16(link), nil, nil, windows.SW_SHOWNORMAL)
					}
					return 0, true
				}
				if l == wmRBtnUp || l == wmLBtnUp {
					if t.showMenu() {
						go onStop()
					}
				}
				return 0, true
			case wmSetTip:
				t.notify(nimModify)
				return 0, true
			case wmNotify:
				if t.added.Load() {
					t.balloon()
				}
				return 0, true
			case wmAddIcon:
				t.add()
				return 0, true
			case wmClose:
				t.notify(nimDelete)
				procDestroyWindow.Call(hwnd)
				return 0, true
			case wmDestroy:
				handlers.Delete(hwnd)
				procPostQuitMessage.Call(0)
				return 0, true
			}
			return 0, false
		}))
		if !t.add() {
			go t.retryAdd()
		}
		ready <- nil
		messageLoop(0)
	}()
	if err := <-ready; err != nil {
		<-t.done
		return nil, err
	}
	return t, nil
}

func (t *winTray) notify(op uintptr) bool {
	icon := appIcon()
	nid := notifyIconData{Wnd: t.hwnd, ID: 1, Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTrayIcon, Icon: icon}
	nid.Size = uint32(unsafe.Sizeof(nid))
	t.mu.Lock()
	tip, _ := windows.UTF16FromString(t.tip)
	t.mu.Unlock()
	copy(nid.Tip[:len(nid.Tip)-1], tip)
	r, _, _ := procShellNotifyIcon.Call(op, uintptr(unsafe.Pointer(&nid)))
	return r != 0
}

// balloon shows the pending notification (Notify) from the tray icon.
func (t *winTray) balloon() {
	icon := appIcon()
	nid := notifyIconData{Wnd: t.hwnd, ID: 1, Flags: nifInfo | nifIcon, Icon: icon, InfoFlags: niifInfo}
	nid.Size = uint32(unsafe.Sizeof(nid))
	t.mu.Lock()
	title, _ := windows.UTF16FromString(t.infoTitle)
	info, _ := windows.UTF16FromString(t.info)
	t.mu.Unlock()
	copy(nid.InfoTitle[:len(nid.InfoTitle)-1], title)
	copy(nid.Info[:len(nid.Info)-1], info)
	procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

// Notify shows a Windows notification from the tray icon.
func (t *winTray) Notify(title, msg string) {
	t.NotifyLink(title, msg, "")
}

// NotifyLink is Notify whose balloon opens url when clicked (GMKeep ADR 0225
// §5: the notes of the version just installed). Only http(s) links open.
func (t *winTray) NotifyLink(title, msg, url string) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		url = ""
	}
	t.mu.Lock()
	t.infoTitle, t.info, t.infoURL = title, msg, url
	t.mu.Unlock()
	procPostMessage.Call(t.hwnd, wmNotify, 0, 0)
}

// showMenu shows "Parar leitura" and reports whether it was picked.
func (t *winTray) showMenu() bool {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return false
	}
	defer procDestroyMenu.Call(menu)
	t.mu.Lock()
	stopped := t.stopped
	t.mu.Unlock()
	label := i18n.T("stopReading")
	if t.label != "" {
		label = t.label
	}
	flags := uintptr(mfString)
	if stopped {
		label, flags = i18n.T("sendingReading"), mfString|mfGrayed
	}
	procAppendMenu.Call(menu, flags, idStop, uintptr(unsafe.Pointer(utf16(label))))
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForeground.Call(t.hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmReturnCmd|tpmRightBtn, uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	procPostMessage.Call(t.hwnd, wmNull, 0, 0)
	if cmd != idStop || stopped {
		return false
	}
	t.mu.Lock()
	t.stopped = true
	t.mu.Unlock()
	return true
}

// SetTip changes the tooltip. It is only called once the reading ended, so
// the menu item turns into "Enviando a leitura…" too.
func (t *winTray) SetTip(tip string) {
	t.mu.Lock()
	t.tip = tip
	t.stopped = true
	t.mu.Unlock()
	procPostMessage.Call(t.hwnd, wmSetTip, 0, 0)
}

func (t *winTray) Close() {
	procPostMessage.Call(t.hwnd, wmClose, 0, 0)
	<-t.done
}
