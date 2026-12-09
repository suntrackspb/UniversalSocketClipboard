package main

/*
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
char* chooseProfile(void);
char* promptAddress(const char*);
void alertError(const char*);
void enableReopen(void);
*/
import "C"

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/denisuvarov/openwrt-clipboard/internal/client"
)

var reopenMenu chan struct{}

//export desktopReopen
func desktopReopen() {
	select {
	case reopenMenu <- struct{}{}:
	default:
	}
}

func claimInstance(reopen chan struct{}) (func(), error) {
	dir, err := client.ConfigDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "desktop.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	reopenMenu = reopen
	C.enableReopen()
	return func() { f.Close() }, nil
}

func showError(err error) {
	text := C.CString(err.Error())
	defer C.free(unsafe.Pointer(text))
	C.alertError(text)
}

func promptServer(current string) (string, bool, error) {
	text := C.CString(current)
	defer C.free(unsafe.Pointer(text))
	out := C.promptAddress(text)
	if out == nil {
		return "", false, nil
	}
	defer C.free(unsafe.Pointer(out))
	return C.GoString(out), true, nil
}

const agentID = "com.universalsocketclipboard.desktop"

func loginPath() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", agentID+".plist"), err
}

func loginEnabled() (bool, error) {
	p, err := loginPath()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func setLogin(enable bool) error {
	p, err := loginPath()
	if err != nil {
		return err
	}
	if !enable {
		err := os.Remove(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var path bytes.Buffer
	if err := xml.EscapeText(&path, []byte(exe)); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>` + agentID + `</string>
<key>ProgramArguments</key><array><string>` + path.String() + `</string></array>
<key>LimitLoadToSessionType</key><string>Aqua</string><key>RunAtLoad</key><true/></dict></plist>`
	return os.WriteFile(p, []byte(doc), 0600)
}

func pickProfile() (string, error) {
	out := C.chooseProfile()
	if out == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(out))
	return C.GoString(out), nil
}
