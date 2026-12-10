package pairing

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const invitePrefix = "clip1."
const inviteEndpoint = "/pair/v1"
const inviteTTL = 10 * time.Minute

var deviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)

type invitation struct {
	Host  string `json:"host"`
	Cert  []byte `json:"cert"`
	Token []byte `json:"token"`
}
type grant struct {
	Name    string
	Expires time.Time
}

// IsInvitation identifies a copied enrollment code before clipboard synchronization.
func IsInvitation(text string) bool {
	raw, ok := strings.CutPrefix(strings.TrimSpace(text), invitePrefix)
	if !ok || len(raw) > 16384 {
		return false
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	var inv invitation
	return err == nil && json.Unmarshal(data, &inv) == nil && len(inv.Token) == 32 && len(inv.Cert) > 0
}

func tokenID(token []byte) string {
	sum := sha256.Sum256(token)
	return hex.EncodeToString(sum[:])
}

// Invite is an administrative, local operation. Only the token digest is stored.
func Invite(dir, name, listen string) (string, error) {
	if !deviceName.MatchString(name) {
		return "", errors.New("use a device name of 1–63 letters, digits, underscores or hyphens")
	}
	if _, err := os.Stat(filepath.Join(dir, "devices", name+".crt")); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return "", err
		}
		return "", errors.New("device name already enrolled")
	}
	data, err := os.ReadFile(filepath.Join(dir, "server.crt"))
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return "", errors.New("invalid server certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", err
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	if host == "" || (net.ParseIP(host) != nil && net.ParseIP(host).IsUnspecified()) {
		switch {
		case len(cert.IPAddresses) > 0:
			host = cert.IPAddresses[0].String()
		case len(cert.DNSNames) > 0:
			host = cert.DNSNames[0]
		default:
			return "", errors.New("server certificate has no hostname")
		}
	}
	if err := cert.VerifyHostname(host); err != nil {
		return "", err
	}
	inv := invitation{Host: net.JoinHostPort(host, port), Cert: cert.Raw, Token: make([]byte, 32)}
	if _, err = rand.Read(inv.Token); err != nil {
		return "", err
	}
	invDir := filepath.Join(dir, "invites")
	if err = os.MkdirAll(invDir, 0700); err != nil {
		return "", err
	}
	// Expired grants, including retry receipts, are no longer usable.
	entries, err := os.ReadDir(invDir)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".used")
		if _, err := hex.DecodeString(id); len(id) != 64 || err != nil || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(invDir, entry.Name())
		data, err := os.ReadFile(path)
		var previous grant
		if err == nil && json.Unmarshal(data, &previous) == nil && !time.Now().Before(previous.Expires) {
			os.Remove(path)
		}
	}
	record, err := json.Marshal(grant{Name: name, Expires: time.Now().Add(inviteTTL)})
	if err != nil {
		return "", err
	}
	if err = writeNew(filepath.Join(invDir, tokenID(inv.Token)), record); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(inv)
	if err != nil {
		return "", err
	}
	return invitePrefix + base64.RawURLEncoding.EncodeToString(encoded), nil
}

// Registration only accepts a public, self-signed client leaf. Existing mTLS
// validation gates the clipboard separately and proves ownership of its key.
func InviteHandler(dir string) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "POST required", 405)
			return
		}
		auth, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		token, err := base64.RawURLEncoding.DecodeString(auth)
		if !ok || err != nil || len(token) != 32 || r.TLS == nil || len(r.Header.Values("Origin")) != 0 {
			http.Error(w, "invitation required", 403)
			return
		}
		path := filepath.Join(dir, "invites", tokenID(token))
		if _, err := os.Stat(path); err != nil {
			if _, err := os.Stat(path + ".used"); err != nil {
				http.Error(w, "invalid or expired invitation", http.StatusForbidden)
				return
			}
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
		if err != nil {
			http.Error(w, "invalid certificate", 400)
			return
		}
		cert, err := x509.ParseCertificate(raw)
		if err != nil || cert.IsCA || len(cert.ExtKeyUsage) != 1 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth || cert.KeyUsage != x509.KeyUsageDigitalSignature || time.Now().Before(cert.NotBefore) || time.Now().After(cert.NotAfter) || cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) != nil {
			http.Error(w, "invalid device certificate", 400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		data, err := os.ReadFile(path)
		spent := errors.Is(err, os.ErrNotExist)
		if spent {
			data, err = os.ReadFile(path + ".used")
		}
		var g grant
		if err != nil || json.Unmarshal(data, &g) != nil || !deviceName.MatchString(g.Name) || !time.Now().Before(g.Expires) {
			http.Error(w, "invalid or expired invitation", 403)
			return
		}
		devicePath := filepath.Join(dir, "devices", g.Name+".crt")
		public := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})
		if spent {
			// A lost response can be retried by the original device. Never
			// restore a revoked certificate or accept a different public key.
			previous, err := os.ReadFile(devicePath)
			if err != nil || !bytes.Equal(previous, public) {
				http.Error(w, "invitation already used", 409)
				return
			}
		} else {
			if err := os.Rename(path, path+".used"); err != nil {
				http.Error(w, "cannot consume invitation", 409)
				return
			}
			if err := writeNew(devicePath, public); err != nil {
				http.Error(w, "cannot enroll device", 409)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// Redeem keeps a retryable private identity on the device. Only the public
// certificate is posted, over TLS pinned to the certificate in the invitation.
func Redeem(ctx context.Context, dir, code string) (address, filename string, err error) {
	bad := errors.New("Некорректное приглашение. Вставьте строку clip1.… целиком.")
	raw, ok := strings.CutPrefix(strings.TrimSpace(code), invitePrefix)
	if !ok || len(raw) > 16384 {
		return "", "", bad
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	var inv invitation
	if err != nil || json.Unmarshal(b, &inv) != nil || len(inv.Token) != 32 {
		return "", "", bad
	}
	host, port, err := net.SplitHostPort(inv.Host)
	n, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || n == 0 || host == "" || strings.ContainsAny(inv.Host, "/\\?#@% \r\n\t") {
		return "", "", bad
	}
	server, err := x509.ParseCertificate(inv.Cert)
	if err != nil || server.IsCA || server.VerifyHostname(host) != nil {
		return "", "", bad
	}
	roots := x509.NewCertPool()
	roots.AddCert(server)
	filename = "device-" + tokenID(b) + ".clipprofile"
	path := filepath.Join(dir, filename)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", "", err
		}
		name, _ := os.Hostname()
		cert, key, err := identity(name, x509.ExtKeyUsageClientAuth)
		if err != nil {
			return "", "", err
		}
		serverPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Raw})
		data, err = json.Marshal(profile{ServerCert: string(serverPEM), DeviceCert: string(cert), DeviceKey: string(key)})
		if err != nil {
			return "", "", err
		}
		if err = writeNew(path, data); err != nil {
			return "", "", err
		}
	} else if err != nil {
		return "", "", err
	}
	creds, err := ClientTLS(data)
	if err != nil {
		return "", "", err
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}}
	defer tr.CloseIdleConnections()
	h := http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+inv.Host+inviteEndpoint, bytes.NewReader(creds.Certificates[0].Certificate[0]))
	if err != nil {
		return "", "", bad
	}
	req.Header.Set("Authorization", "Bearer "+base64.RawURLEncoding.EncodeToString(inv.Token))
	req.Header.Set("Content-Type", "application/pkix-cert")
	res, err := h.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("Подключение к %s: %w", inv.Host, err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNoContent:
		return "wss://" + inv.Host + "/ws", filename, nil
	case 403, 409:
		return "", "", errors.New("Приглашение истекло или уже использовано. Запросите новое на сервере.")
	default:
		return "", "", fmt.Errorf("Сервер не принял приглашение (HTTP %d). Проверьте версию сервера.", res.StatusCode)
	}
}
