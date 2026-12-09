package client

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denisuvarov/openwrt-clipboard/internal/pairing"
	"github.com/denisuvarov/openwrt-clipboard/internal/protocol"
	"github.com/denisuvarov/openwrt-clipboard/internal/server"
	"github.com/gorilla/websocket"
)

func TestOnlyPairedDevicesCanReadSnapshot(t *testing.T) {
	dir := t.TempDir()
	if err := pairing.Init(dir, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	hub := server.NewHub()
	go hub.Run()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { server.HandleWebSocket(hub, w, r) }))
	cfg, err := pairing.ServerTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv.TLS = cfg
	srv.StartTLS()
	defer srv.Close()
	address := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	issue := func(dir, name string) *tls.Config {
		path := filepath.Join(dir, name+".clipprofile")
		if err := pairing.Issue(dir, path); err != nil {
			t.Fatal(err)
		}
		tlsConfig, err := LoadProfile(path)
		if err != nil {
			t.Fatal(err)
		}
		return tlsConfig
	}
	device := issue(dir, "laptop")
	paired := websocket.Dialer{TLSClientConfig: device}
	conn, _, err := paired.Dial(address, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(protocol.NewMessage(protocol.TypeClipboardUpdate, "laptop", "test clipboard")); err != nil {
		t.Fatal(err)
	}
	// Confirm that the snapshot reached the hub before testing access to it.
	if err := conn.WriteJSON(protocol.NewMessage(protocol.TypePing, "laptop", "")); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var response protocol.Message
	if err := conn.ReadJSON(&response); err != nil || response.Type != protocol.TypePong {
		t.Fatalf("sync: %v", err)
	}

	assertDenied := func(name string, cfg *tls.Config, headers http.Header) {
		t.Helper()
		d := websocket.Dialer{TLSClientConfig: cfg}
		c, _, err := d.Dial(address, headers)
		if err == nil {
			c.Close()
			t.Fatalf("%s subscribed", name)
		}
	}
	anonymous := device.Clone()
	anonymous.Certificates = nil
	assertDenied("unpaired", anonymous, nil)
	foreignDir := t.TempDir()
	if err := pairing.Init(foreignDir, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	foreign := issue(foreignDir, "foreign")
	assertDenied("untrusted server", foreign, nil)
	foreign.RootCAs = device.RootCAs
	assertDenied("untrusted device", foreign, nil)
	wrongHost := device.Clone()
	wrongHost.ServerName = "different.test"
	assertDenied("wrong server identity", wrongHost, nil)
	assertDenied("browser origin", device, http.Header{"Origin": {"https://example.test"}})
	phone := issue(dir, "phone")
	reader := websocket.Dialer{TLSClientConfig: phone}
	c, _, err := reader.Dial(address, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := c.ReadJSON(&response); err != nil || response.Content != "test clipboard" {
		t.Fatalf("paired snapshot: %v", err)
	}
	c.Close()
	if err := os.Remove(filepath.Join(dir, "devices", "phone.crt")); err != nil {
		t.Fatal(err)
	}
	assertDenied("revoked", phone, nil)
	var contacted atomic.Bool
	httpOnly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { contacted.Store(true) }))
	defer httpOnly.Close()
	plain := NewWSClient("ws"+strings.TrimPrefix(httpOnly.URL, "http")+"/ws", "client", false, device)
	if _, err := plain.dial(); err == nil || contacted.Load() {
		t.Fatal("client attempted plaintext transport")
	}
}
