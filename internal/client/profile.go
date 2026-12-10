package client

import (
	"context"
	"crypto/tls"
	"os"
	"path/filepath"
	"regexp"

	"github.com/denisuvarov/openwrt-clipboard/internal/pairing"
)

var pairedFilename = regexp.MustCompile(`^device-[0-9a-f]{64}\.clipprofile$`)

func PairDevice(ctx context.Context, code string) (string, *tls.Config, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", nil, err
	}
	address, file, err := pairing.Redeem(ctx, dir, code)
	if err != nil {
		return "", nil, err
	}
	cfg, err := LoadProfile(filepath.Join(dir, file))
	if err != nil {
		return "", nil, err
	}
	return address, cfg, saveConnection(address, file)
}

func ProfilePath() (string, error) {
	dir, err := ConfigDir()
	if file, ok := configValue("device-profile="); ok && pairedFilename.MatchString(file) {
		return filepath.Join(dir, file), err
	}
	return filepath.Join(dir, pairing.ProfileName), err
}

func LoadProfile(path string) (*tls.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return pairing.ClientTLS(data)
}

func ImportProfile(source string) (*tls.Config, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, err
	}
	cfg, err := pairing.ClientTLS(data)
	if err != nil {
		return nil, err
	}
	dir, err := ConfigDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, pairing.ProfileName)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".profile-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return nil, err
	}
	if _, selected := configValue("device-profile="); selected {
		if err := updateConfig([]string{"device-profile=" + pairing.ProfileName}); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}
