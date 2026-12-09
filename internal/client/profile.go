package client

import (
	"crypto/tls"
	"os"
	"path/filepath"

	"github.com/denisuvarov/openwrt-clipboard/internal/pairing"
)

func ProfilePath() (string, error) {
	dir, err := ConfigDir()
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
	path, err := ProfilePath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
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
	return cfg, os.Rename(f.Name(), path)
}
