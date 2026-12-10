//go:build (darwin && cgo) || windows

package main

import (
	"context"
	"crypto/tls"
	_ "embed"
	"errors"
	"os"
	"time"

	"github.com/denisuvarov/openwrt-clipboard/internal/client"
	"github.com/getlantern/systray"
)

//go:embed clipboard.png
var templateIcon []byte

//go:embed clipboard.ico
var windowsIcon []byte

func main() {
	reopen := make(chan struct{}, 1)
	release, err := claimInstance(reopen)
	if err != nil {
		showError(err)
		return
	}
	if release == nil {
		return
	}
	defer release()
	systray.Run(func() { menu(reopen) }, nil)
}

type action struct{ kind, value string }
type view struct {
	address, status, profile, last, notice string
	ready, paused, login, busy             bool
	revision                               int
}

type result struct {
	address string
	creds   *tls.Config
	err     error
}

func menu(reopen <-chan struct{}) {
	systray.SetTemplateIcon(templateIcon, windowsIcon)
	state := systray.AddMenuItem("Подключение…", "")
	state.Disable()
	settings := systray.AddMenuItem("Настройки…", "")
	pause := systray.AddMenuItem("Приостановить", "")
	systray.AddSeparator()
	quit := systray.AddMenuItem("Завершить", "")
	actions := make(chan action, 32)
	window, err := newSettingsWindow(actions)
	if err != nil {
		showError(err)
		systray.Quit()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// systray drops menu selections when nobody is receiving. Keep a listener
	// ready even while the controller is loading a file or restarting a session.
	go func() {
		for {
			var kind string
			select {
			case <-settings.ClickedCh:
				kind = "show"
			case <-pause.ClickedCh:
				kind = "pause"
			case <-quit.ClickedCh:
				kind = "quit"
			case <-ctx.Done():
				return
			}
			select {
			case actions <- action{kind: kind}:
			case <-ctx.Done():
				return
			}
		}
	}()
	finished := make(chan result, 1)
	v := view{last: "Обменов ещё не было"}
	v.login, err = loginEnabled()
	if err != nil {
		v.notice = err.Error()
	}
	address, configured := client.LoadServerURL()
	if configured {
		address, err = client.ParseServerAddress(address)
		if err != nil {
			configured = false
			v.notice = err.Error()
		}
	}
	var credentials *tls.Config
	path, err := client.ProfilePath()
	if err == nil {
		credentials, err = client.LoadProfile(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		v.notice = err.Error()
	}
	var session *client.Session
	restart := func(skipSnapshot bool) {
		if session != nil {
			session.Stop()
			session = nil
		}
		if configured && credentials != nil && !v.paused {
			session = client.StartSession(address, "", false, skipSnapshot, credentials)
		}
	}
	restart(false)
	first := true
	var previous view
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		v.address = client.DisplayServerAddress(address)
		v.ready = configured && credentials != nil
		v.profile = "Профиль отсутствует"
		if credentials != nil {
			v.profile = "Профиль устройства установлен"
		}
		switch {
		case !configured:
			v.status = "Требуется настройка подключения"
		case credentials == nil:
			v.status = "Нужен профиль устройства"
		case v.paused:
			v.status = "Синхронизация на паузе"
		case session != nil:
			s := session.Status()
			switch {
			case s.SecurityIssue != "":
				v.status = s.SecurityIssue
			case s.ClipboardError != nil:
				v.status = "Буфер обмена недоступен"
			case s.Connected:
				v.status = "Защищённое подключение"
			case s.Retrying:
				v.status = "Переподключение…"
			default:
				v.status = "Подключение…"
			}
			when, verb := s.LastReceived, "Получено в "
			if s.LastSent.After(when) {
				when, verb = s.LastSent, "Отправлено в "
			}
			if !when.IsZero() {
				v.last = verb + when.Format("15:04:05")
			}
		}
		if first || previous != v {
			window.render(v)
			state.SetTitle(v.status)
			systray.SetTooltip("OpenWRT Clipboard · " + v.status)
			if v.paused {
				pause.SetTitle("Продолжить")
			} else {
				pause.SetTitle("Приостановить")
			}
			if v.ready && !v.busy {
				pause.Enable()
			} else {
				pause.Disable()
			}
			previous = v
		}
		if first && !v.ready {
			window.show()
		}
		first = false
		var a action
		select {
		case <-tick.C:
			continue
		case <-reopen:
			window.show()
			continue
		case a = <-actions:
		case r := <-finished:
			v.busy = false
			if r.err != nil {
				v.notice = r.err.Error()
				continue
			}
			address, configured, credentials = r.address, true, r.creds
			v.notice = "Устройство привязано."
			v.revision++
			restart(false)
			continue
		}
		if a.kind == "show" {
			window.show()
			continue
		}
		if a.kind == "quit" {
			cancel()
			if session != nil {
				session.Stop()
				session = nil
			}
			systray.Quit()
			return
		}
		if v.busy && a.kind != "login" {
			continue
		}
		switch a.kind {
		case "pair":
			v.busy = true
			v.notice = "Проверяем приглашение…"
			go func(code string) {
				addr, creds, err := client.PairDevice(ctx, code)
				finished <- result{addr, creds, err}
			}(a.value)
		case "address":
			addr, err := client.ParseServerAddress(a.value)
			if err == nil {
				err = client.SaveServerURL(addr)
			}
			if err != nil {
				v.notice = err.Error()
				continue
			}
			changed := !configured || addr != address
			address, configured = addr, true
			v.notice = "Адрес сохранён."
			if changed {
				restart(false)
			}
		case "import":
			cfg, err := client.ImportProfile(a.value)
			if err != nil {
				v.notice = err.Error()
				continue
			}
			credentials = cfg
			v.notice = "Профиль импортирован."
			if !configured {
				v.notice += " Укажите адрес сервера."
			}
			restart(false)
		case "error":
			v.notice = a.value
		case "pause":
			if v.ready {
				v.paused = !v.paused
				restart(true)
			}
		case "login":
			if err := setLogin(!v.login); err != nil {
				v.notice = err.Error()
			} else {
				v.login = !v.login
			}
		}
	}
}
