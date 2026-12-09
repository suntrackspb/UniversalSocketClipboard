package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func claimInstance(reopen chan struct{}) (func(), error) {
	name, _ := windows.UTF16PtrFromString(`Local\UniversalSocketClipboard.Desktop`)
	event, err := windows.CreateEvent(nil, 0, 0, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		defer windows.CloseHandle(event)
		return nil, windows.SetEvent(event)
	}
	if err != nil {
		return nil, err
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			result, err := windows.WaitForSingleObject(event, windows.INFINITE)
			if err != nil || result != windows.WAIT_OBJECT_0 {
				return
			}
			select {
			case <-stop:
				return
			default:
			}
			select {
			case reopen <- struct{}{}:
			default:
			}
		}
	}()
	return func() { close(stop); windows.SetEvent(event); <-done; windows.CloseHandle(event) }, nil
}

func showError(err error) {
	title, _ := windows.UTF16PtrFromString("OpenWRT Clipboard")
	text, _ := windows.UTF16PtrFromString(err.Error())
	windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0,
		uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10010)
}

func promptServer(current string) (string, bool, error) {
	const prompt = `Add-Type -AssemblyName Microsoft.VisualBasic
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
[Console]::Write([Microsoft.VisualBasic.Interaction]::InputBox('Введите IP и порт сервера, например 192.168.1.1:9090.', 'OpenWRT Clipboard', $env:CLIPBOARD_SERVER_INPUT))`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", prompt)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "CLIPBOARD_SERVER_INPUT="+current)
	out, err := cmd.Output()
	return string(out), len(out) > 0, err
}

func pickProfile() (string, error) {
	const prompt = `Add-Type -AssemblyName System.Windows.Forms
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
$dialog = New-Object System.Windows.Forms.OpenFileDialog
$dialog.Filter = 'OpenWRT Clipboard (*.clipprofile)|*.clipprofile'
if ($dialog.ShowDialog() -eq 'OK') { [Console]::Write($dialog.FileName) }`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", prompt)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	data, err := cmd.Output()
	return string(data), err
}

const loginKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const loginName = "OpenWRT Clipboard"

func loginEnabled() (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, loginKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	_, _, err = k.GetStringValue(loginName)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func setLogin(enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, loginKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		err := k.DeleteValue(loginName)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	path, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(loginName, `"`+path+`"`)
}
