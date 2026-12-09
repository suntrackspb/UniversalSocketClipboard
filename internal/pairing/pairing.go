// Package pairing provisions mutually authenticated TLS for a small private LAN.
// Each peer trusts individual self-signed leaf certificates. No CA signing key
// is copied to clients and issuing a new device does not change server identity.
package pairing

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const ProfileName = "device.clipprofile"

type profile struct {
	ServerCert string `json:"server_certificate"`
	DeviceCert string `json:"device_certificate"`
	DeviceKey  string `json:"device_private_key"`
}

func identity(name string, usage x509.ExtKeyUsage) (cert, key []byte, err error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	leaf := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(5, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage},
		BasicConstraintsValid: true,
	}
	if usage == x509.ExtKeyUsageServerAuth {
		if ip := net.ParseIP(name); ip != nil {
			leaf.IPAddresses = []net.IP{ip}
		} else {
			leaf.DNSNames = []string{name}
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &private.PublicKey, private)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(private)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), nil
}

func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func Init(dir, host string) error {
	if host == "" || strings.ContainsAny(host, " */\\?#@\r\n\t") || (strings.Contains(host, ":") && net.ParseIP(host) == nil) {
		return errors.New("use the server IP or DNS hostname without port")
	}
	cert, key, err := identity(host, x509.ExtKeyUsageServerAuth)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "devices"), 0700); err != nil {
		return err
	}
	idPath := filepath.Join(dir, "server.pem")
	if err := writeNew(idPath, append(cert, key...)); err != nil {
		return err
	}
	if err := writeNew(filepath.Join(dir, "server.crt"), cert); err != nil {
		os.Remove(idPath)
		return err
	}
	return nil
}

// Issue writes a portable private profile and enrolls only its public certificate.
// Use a descriptive filename per device so it can also be revoked individually.
func Issue(dir, path string) error {
	base := filepath.Base(path)
	if filepath.Ext(base) != ".clipprofile" || base == ".clipprofile" {
		return errors.New("choose a device filename ending in .clipprofile")
	}
	serverCert, err := os.ReadFile(filepath.Join(dir, "server.crt"))
	if err != nil {
		return err
	}
	cert, key, err := identity(strings.TrimSuffix(base, ".clipprofile"), x509.ExtKeyUsageClientAuth)
	if err != nil {
		return err
	}
	data, err := json.Marshal(profile{ServerCert: string(serverCert), DeviceCert: string(cert), DeviceKey: string(key)})
	if err != nil {
		return err
	}
	if _, err := ClientTLS(data); err != nil {
		return err
	}
	if err := writeNew(path, data); err != nil {
		return err
	}
	if err := writeNew(filepath.Join(dir, "devices", strings.TrimSuffix(base, ".clipprofile")+".crt"), cert); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

func ClientTLS(data []byte) (*tls.Config, error) {
	var p profile
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, errors.New("invalid device profile")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(p.ServerCert)) {
		return nil, errors.New("invalid server certificate in profile")
	}
	cert, err := tls.X509KeyPair([]byte(p.DeviceCert), []byte(p.DeviceKey))
	if err != nil {
		return nil, errors.New("invalid device identity in profile")
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, Certificates: []tls.Certificate{cert}}, nil
}

func ServerTLS(dir string) (*tls.Config, error) {
	path := filepath.Join(dir, "server.pem")
	cert, err := tls.LoadX509KeyPair(path, path)
	if err != nil {
		return nil, err
	}
	devices := filepath.Join(dir, "devices")
	if _, err := os.ReadDir(devices); err != nil {
		return nil, err
	}
	base := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert},
		ClientAuth: tls.VerifyClientCertIfGiven, SessionTicketsDisabled: true}
	// Re-read public device certificates at each new connection so enrollment
	// and revocation work without a daemon reload. Existing sockets end on restart.
	config := base.Clone()
	config.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		entries, err := os.ReadDir(devices)
		if err != nil {
			return nil, err
		}
		roots := x509.NewCertPool()
		for _, entry := range entries {
			if filepath.Ext(entry.Name()) != ".crt" || entry.IsDir() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(devices, entry.Name()))
			if err != nil {
				return nil, err
			}
			if !roots.AppendCertsFromPEM(data) {
				return nil, fmt.Errorf("invalid device certificate %s", entry.Name())
			}
		}
		next := base.Clone()
		next.ClientCAs = roots
		return next, nil
	}
	return config, nil
}
