package client

import (
	"bufio"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Config filename inside the config directory.
const configFileName = "config"

// ConfigDir returns the directory for the client config file per OS:
//   - Linux:   $XDG_CONFIG_HOME/clipboard-client  (default ~/.config/clipboard-client)
//   - macOS:   ~/Library/Application Support/clipboard-client
//   - Windows: %APPDATA%\clipboard-client
func ConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	switch runtime.GOOS {
	case "windows":
		// Prefer APPDATA (roaming); fallback to user profile.
		appData := os.Getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "clipboard-client"), nil
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "clipboard-client"), nil
	default:
		// Linux and other Unix: XDG_CONFIG_HOME, default ~/.config
		configHome := os.Getenv("XDG_CONFIG_HOME")
		if configHome == "" {
			configHome = filepath.Join(home, ".config")
		}
		return filepath.Join(configHome, "clipboard-client"), nil
	}
}

// ConfigPath returns the full path to the config file.
func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFileName), nil
}

// LoadServerURL reads the config file and returns the server URL if the "server" key is set.
// Format: one line "server=ws://...", lines starting with # are ignored.
// Returns ("", false) if the file does not exist or "server" is not set.
func LoadServerURL() (string, bool) { return configValue("server=") }

func configValue(prefix string) (string, bool) {
	path, err := ConfigPath()
	if err != nil {
		return "", false
	}

	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, prefix) {
			url := strings.TrimSpace(strings.TrimPrefix(line, prefix))
			if url != "" {
				return url, true
			}
		}
	}
	return "", false
}

// ParseServerAddress expands host:port and upgrades legacy ws URLs to TLS.
func ParseServerAddress(input string) (string, error) {
	address := strings.TrimSpace(input)
	invalid := errors.New("Укажите IP и порт, например 192.168.1.1:9090")
	if !strings.Contains(address, "://") {
		host, port, err := net.SplitHostPort(address)
		if err != nil || host == "" || strings.ContainsAny(address, "/?#@") {
			return "", invalid
		}
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", invalid
		}
		address = "wss://" + address + "/ws"
	}
	u, err := url.ParseRequestURI(address)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Hostname() == "" || strings.ContainsAny(address, "\r\n#") {
		return "", invalid
	}
	// Upgrade existing configuration on read. Never retry with plaintext.
	if u.Scheme == "ws" {
		u.Scheme = "wss"
		address = u.String()
	}
	return address, nil
}

// DisplayServerAddress shortens a URL only when the shorthand round-trips exactly.
func DisplayServerAddress(address string) string {
	short := strings.TrimSuffix(strings.TrimPrefix(address, "wss://"), "/ws")
	if full, err := ParseServerAddress(short); err == nil && full == address {
		return short
	}
	return address
}

// SaveServerURL preserves comments and other keys and atomically replaces the config.
func SaveServerURL(address string) error {
	return saveConnection(address, "")
}

func saveConnection(address, profileFile string) error {
	address, err := ParseServerAddress(address)
	if err != nil {
		return err
	}
	values := []string{"server=" + address}
	if profileFile != "" {
		values = append(values, "device-profile="+profileFile)
	}
	return updateConfig(values)
}

func updateConfig(values []string) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := append([]string(nil), values...)
	if len(data) > 0 {
		for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			key, _, ok := strings.Cut(strings.TrimSpace(line), "=")
			replaced := false
			for _, value := range values {
				if ok && strings.HasPrefix(value, key+"=") {
					replaced = true
					break
				}
			}
			if !replaced {
				lines = append(lines, line)
			}
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(strings.Join(lines, "\n") + "\n")
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
