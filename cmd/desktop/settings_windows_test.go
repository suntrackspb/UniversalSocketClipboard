package main

import (
	"testing"
	"time"
	"unsafe"

	"github.com/lxn/win"
)

// Exercise the actual HWND and message loop without using the user's clipboard,
// registry or connection profile. Run on Windows with an available desktop.
func TestSettingsWindow(t *testing.T) {
	actions := make(chan action, 4)
	w, err := newSettingsWindow(actions)
	if err != nil {
		t.Fatal(err)
	}
	defer win.PostMessage(w.hwnd, win.WM_CLOSE, 0, 0)
	w.render(view{address: "127.0.0.1:9090"})
	w.show()
	win.SendMessage(w.hwnd, showSettings, 0, 0)
	address := win.GetDlgItem(w.hwnd, idAddress)
	win.SendMessage(w.hwnd, refreshSettings, 0, 0)
	if !win.IsWindowVisible(w.hwnd) || windowText(address) != "127.0.0.1:9090" {
		t.Fatal("settings or address missing")
	}
	win.SendMessage(address, win.WM_SETTEXT, 0, uintptr(unsafe.Pointer(wide("localhost:9091"))))
	win.SendMessage(w.hwnd, refreshSettings, 0, 0)
	win.SendMessage(win.GetDlgItem(w.hwnd, idSave), win.BM_CLICK, 0, 0)
	select {
	case a := <-actions:
		if a != (action{"address", "localhost:9091"}) {
			t.Fatal(a)
		}
	case <-time.After(time.Second):
		t.Fatal("save button did not dispatch")
	}
	win.SendMessage(w.hwnd, win.WM_CLOSE, 0, 0)
	if win.IsWindowVisible(w.hwnd) {
		t.Fatal("window still visible")
	}
	win.SendMessage(w.hwnd, showSettings, 0, 0)
	if !win.IsWindowVisible(w.hwnd) {
		t.Fatal("window did not reopen")
	}
}
