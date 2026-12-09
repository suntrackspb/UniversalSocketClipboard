//go:build (darwin && cgo) || windows

package main

import (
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

func menu(reopen <-chan struct{}) {
	systray.SetTemplateIcon(templateIcon, windowsIcon)
	systray.SetTooltip("OpenWRT Clipboard")
	state := systray.AddMenuItem("Подключение…", "")
	state.Disable()
	exchange := systray.AddMenuItem("Обменов ещё не было", "")
	exchange.Disable()
	systray.AddSeparator()
	pause := systray.AddMenuItem("Приостановить", "")
	settings := systray.AddMenuItem("Адрес сервера…", "")
	profileItem := systray.AddMenuItem("Импортировать профиль устройства…", "")
	auto, err := loginEnabled()
	login := systray.AddMenuItemCheckbox("Запускать при входе", "", auto)
	if err != nil {
		showError(err)
	}
	systray.AddSeparator()
	quit := systray.AddMenuItem("Завершить", "")

	address, configured := client.LoadServerURL()
	if configured {
		normalized, err := client.ParseServerAddress(address)
		if err != nil {
			showError(err)
			configured = false
		} else {
			address = normalized
		}
	} else {
		address = client.DefaultServerURL
	}
	var credentials *tls.Config
	path, err := client.ProfilePath()
	if err == nil {
		credentials, err = client.LoadProfile(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		showError(err)
	}
	var session *client.Session
	var lastState, lastExchange string
	start := func(skipSnapshot bool) {
		if credentials != nil && configured {
			session = client.StartSession(address, "", false, skipSnapshot, credentials)
			pause.Enable()
		}
	}
	configure := func() {
		value := client.DisplayServerAddress(address)
		for {
			input, ok, err := promptServer(value)
			if err != nil {
				showError(err)
				return
			}
			if !ok {
				return
			}
			value = input
			normalized, err := client.ParseServerAddress(input)
			if err != nil {
				showError(err)
				continue
			}
			if err := client.SaveServerURL(normalized); err != nil {
				showError(err)
				continue
			}
			firstSetup := !configured
			changed := normalized != address
			address, configured = normalized, true
			if firstSetup {
				start(false)
			} else if changed && session != nil {
				session.Stop()
				start(false)
			}
			return
		}
	}
	importProfile := func() {
		source, err := pickProfile()
		if err != nil {
			showError(err)
			return
		}
		if source == "" {
			return
		}
		cfg, err := client.ImportProfile(source)
		if err != nil {
			showError(err)
			return
		}
		wasPaused := credentials != nil && session == nil
		if session != nil {
			session.Stop()
			session = nil
		}
		credentials = cfg
		if !wasPaused {
			start(false)
		}
	}
	pause.Disable()
	if configured {
		start(false)
	} else {
		configure()
	}
	if configured && credentials == nil {
		importProfile()
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		label := "На паузе"
		if credentials == nil {
			label = "Нужен профиль устройства"
		}
		if !configured {
			label = "Укажите адрес сервера"
		}
		if session != nil {
			s := session.Status()
			switch {
			case s.SecurityIssue != "":
				label = s.SecurityIssue
			case s.ClipboardError != nil:
				label = "Буфер обмена недоступен"
			case s.Connected:
				label = "Защищённое подключение"
			case s.Retrying:
				label = "Переподключение…"
			default:
				label = "Подключение…"
			}
			when, action := s.LastReceived, "Получено в "
			if s.LastSent.After(when) {
				when, action = s.LastSent, "Отправлено в "
			}
			if !when.IsZero() {
				title := action + when.Format("15:04:05")
				if title != lastExchange {
					exchange.SetTitle(title)
					lastExchange = title
				}
			}
		}
		if label != lastState {
			state.SetTitle(label)
			systray.SetTooltip("OpenWRT Clipboard · " + label)
			lastState = label
		}
		select {
		case <-tick.C:
		case <-pause.ClickedCh:
			if session != nil {
				session.Stop()
				session = nil
				pause.SetTitle("Продолжить")
			} else {
				start(true)
				pause.SetTitle("Приостановить")
			}
		case <-reopen:
			configure()
		case <-settings.ClickedCh:
			configure()
		case <-profileItem.ClickedCh:
			importProfile()
		case <-login.ClickedCh:
			if err := setLogin(!login.Checked()); err != nil {
				showError(err)
				continue
			}
			if login.Checked() {
				login.Uncheck()
			} else {
				login.Check()
			}
		case <-quit.ClickedCh:
			if session != nil {
				session.Stop()
			}
			systray.Quit()
			return
		}
	}
}
