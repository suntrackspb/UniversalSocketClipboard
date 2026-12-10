package main

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

const (
	idStatus = iota + 100
	idLast
	idPause
	idInvite
	idPair
	idProfile
	idImport
	idAddress
	idSave
	idLogin
	idNotice
)
const showSettings = win.WM_APP + 1
const refreshSettings = win.WM_APP + 2

type settingsWindow struct {
	hwnd               win.HWND
	actions            chan<- action
	mu                 sync.Mutex
	pending, displayed view
}

func wide(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func newSettingsWindow(actions chan<- action) (*settingsWindow, error) {
	w := &settingsWindow{actions: actions}
	ready := make(chan error, 1)
	go w.run(ready)
	return w, <-ready
}
func (w *settingsWindow) show() { win.PostMessage(w.hwnd, showSettings, 0, 0) }
func (w *settingsWindow) render(v view) {
	w.mu.Lock()
	w.pending = v
	w.mu.Unlock()
	win.PostMessage(w.hwnd, refreshSettings, 0, 0)
}
func uiFont(size, weight int32) win.HFONT {
	f := win.LOGFONT{LfHeight: -size, LfWeight: weight}
	copy(f.LfFaceName[:], utf16.Encode([]rune("Segoe UI")))
	return win.CreateFontIndirect(&f)
}

func (w *settingsWindow) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance := win.GetModuleHandle(nil)
	class := win.WNDCLASSEX{HInstance: instance, LpszClassName: wide("OpenWRTClipboardSettings"),
		LpfnWndProc: syscall.NewCallback(w.handle), HbrBackground: win.GetSysColorBrush(win.COLOR_BTNFACE),
		HCursor: win.LoadCursor(0, win.MAKEINTRESOURCE(win.IDC_ARROW))}
	class.CbSize = uint32(unsafe.Sizeof(class))
	if win.RegisterClassEx(&class) == 0 {
		ready <- fmt.Errorf("RegisterClassEx: %w", syscall.GetLastError())
		return
	}
	style := uint32(win.WS_CAPTION | win.WS_SYSMENU | win.WS_MINIMIZEBOX)
	rect := win.RECT{Right: 596, Bottom: 473}
	win.AdjustWindowRect(&rect, style, false)
	w.hwnd = win.CreateWindowEx(0, class.LpszClassName, wide("OpenWRT Clipboard — Настройки"), style,
		win.CW_USEDEFAULT, win.CW_USEDEFAULT, rect.Right-rect.Left, rect.Bottom-rect.Top, 0, 0, instance, nil)
	if w.hwnd == 0 {
		ready <- fmt.Errorf("CreateWindowEx: %w", syscall.GetLastError())
		return
	}
	body, heading := uiFont(16, 400), uiFont(19, 600)
	defer win.DeleteObject(win.HGDIOBJ(body))
	defer win.DeleteObject(win.HGDIOBJ(heading))
	var createErr error
	add := func(id int, class, title string, x, y, width, height int32, style, ex uint32, font win.HFONT) {
		h := win.CreateWindowEx(ex, wide(class), wide(title), win.WS_CHILD|win.WS_VISIBLE|style, x, y, width, height, w.hwnd, win.HMENU(id), instance, nil)
		if h == 0 {
			createErr = fmt.Errorf("CreateWindowEx(%s): %w", class, syscall.GetLastError())
			return
		}
		win.SendMessage(h, win.WM_SETFONT, uintptr(font), 1)
	}
	label := func(id int, title string, y, height int32, font win.HFONT) {
		add(id, "STATIC", title, 24, y, 548, height, 0, 0, font)
	}
	button := func(id int, title string, y int32) {
		add(id, "BUTTON", title, 392, y, 180, 31, win.WS_TABSTOP, 0, body)
	}
	edit := func(id int, y int32, extra uint32) {
		add(id, "EDIT", "", 24, y, 354, 30, win.WS_TABSTOP|win.ES_AUTOHSCROLL|extra, win.WS_EX_CLIENTEDGE, body)
	}
	label(idStatus, "", 18, 46, heading)
	add(idLast, "STATIC", "", 24, 65, 354, 24, 0, 0, body)
	button(idPause, "Приостановить", 59)
	label(0, "Привязка устройства", 108, 26, heading)
	label(0, "Одноразовое приглашение с сервера", 141, 22, body)
	edit(idInvite, 166, win.ES_PASSWORD)
	button(idPair, "Привязать", 166)
	add(idProfile, "STATIC", "", 24, 214, 354, 30, 0, 0, body)
	button(idImport, "Импорт профиля…", 207)
	label(0, "Адрес сервера", 258, 26, heading)
	edit(idAddress, 294, 0)
	button(idSave, "Сохранить", 294)
	win.SendMessage(win.GetDlgItem(w.hwnd, idAddress), win.EM_SETCUEBANNER, 0, uintptr(unsafe.Pointer(wide("192.168.1.1:9090"))))
	add(idLogin, "BUTTON", "Запускать при входе в систему", 24, 349, 460, 28, win.WS_TABSTOP|win.BS_CHECKBOX, 0, body)
	label(idNotice, "", 399, 67, body)
	if createErr != nil {
		win.DestroyWindow(w.hwnd)
		ready <- createErr
		return
	}
	ready <- nil
	var msg win.MSG
	for win.GetMessage(&msg, 0, 0, 0) > 0 {
		if !win.IsDialogMessage(w.hwnd, &msg) {
			win.TranslateMessage(&msg)
			win.DispatchMessage(&msg)
		}
	}
}
func windowText(h win.HWND) string {
	n := win.SendMessage(h, win.WM_GETTEXTLENGTH, 0, 0)
	b := make([]uint16, n+1)
	win.SendMessage(h, win.WM_GETTEXT, uintptr(len(b)), uintptr(unsafe.Pointer(&b[0])))
	return windows.UTF16ToString(b)
}
func (w *settingsWindow) apply() {
	w.mu.Lock()
	v := w.pending
	w.mu.Unlock()
	set := func(id int32, s string) {
		win.SendMessage(win.GetDlgItem(w.hwnd, id), win.WM_SETTEXT, 0, uintptr(unsafe.Pointer(wide(s))))
	}
	if v.address != w.displayed.address || v.revision != w.displayed.revision {
		set(idAddress, v.address)
	}
	if v.revision != w.displayed.revision {
		set(idInvite, "")
	}
	set(idStatus, v.status)
	set(idProfile, v.profile)
	set(idLast, v.last)
	set(idNotice, v.notice)
	if v.paused {
		set(idPause, "Продолжить")
	} else {
		set(idPause, "Приостановить")
	}
	for _, id := range []int32{idPair, idSave, idImport, idInvite, idAddress} {
		win.EnableWindow(win.GetDlgItem(w.hwnd, id), !v.busy)
	}
	win.EnableWindow(win.GetDlgItem(w.hwnd, idPause), v.ready && !v.busy)
	var check uintptr
	if v.login {
		check = win.BST_CHECKED
	}
	win.SendMessage(win.GetDlgItem(w.hwnd, idLogin), win.BM_SETCHECK, check, 0)
	w.displayed = v
}
func (w *settingsWindow) pickFile() {
	buf := make([]uint16, 32768)
	filter := utf16.Encode([]rune("Профиль устройства (*.clipprofile)\x00*.clipprofile\x00\x00"))
	d := win.OPENFILENAME{HwndOwner: w.hwnd, LpstrFilter: &filter[0], LpstrFile: &buf[0], NMaxFile: uint32(len(buf)),
		Flags: win.OFN_FILEMUSTEXIST | win.OFN_NOCHANGEDIR | win.OFN_EXPLORER}
	d.LStructSize = uint32(unsafe.Sizeof(d))
	if win.GetOpenFileName(&d) {
		w.actions <- action{"import", windows.UTF16ToString(buf)}
	} else if err := win.CommDlgExtendedError(); err != 0 {
		w.actions <- action{"error", fmt.Sprintf("Ошибка выбора файла (0x%x)", err)}
	}
}
func (w *settingsWindow) handle(h win.HWND, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case showSettings:
		if win.IsIconic(h) {
			win.ShowWindow(h, win.SW_RESTORE)
		} else {
			win.ShowWindow(h, win.SW_SHOW)
		}
		win.SetForegroundWindow(h)
		return 0
	case refreshSettings:
		w.apply()
		return 0
	case win.WM_CLOSE:
		win.ShowWindow(h, win.SW_HIDE)
		return 0
	case win.WM_DESTROY:
		win.PostQuitMessage(0)
		return 0
	case win.WM_COMMAND:
		if wp>>16 != win.BN_CLICKED {
			break
		}
		switch uint16(wp) {
		case idPair:
			w.actions <- action{"pair", windowText(win.GetDlgItem(h, idInvite))}
		case idSave:
			w.actions <- action{"address", windowText(win.GetDlgItem(h, idAddress))}
		case idPause:
			w.actions <- action{kind: "pause"}
		case idLogin:
			w.actions <- action{kind: "login"}
		case idImport:
			w.pickFile()
		}
	}
	return win.DefWindowProc(h, msg, wp, lp)
}
