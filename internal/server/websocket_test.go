package server

import (
	"github.com/denisuvarov/openwrt-clipboard/internal/pairing"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/denisuvarov/openwrt-clipboard/internal/protocol"
	"github.com/gorilla/websocket"
)

// newTestServer поднимает hub + httptest-сервер с /ws.
func newTestServer(t *testing.T) (string, *websocket.Dialer, func()) {
	t.Helper()
	hub := NewHub()
	go hub.Run()

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		HandleWebSocket(hub, w, r)
	}))

	dir := t.TempDir()
	if err := pairing.Init(dir, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "client.clipprofile")
	if err := pairing.Issue(dir, path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pairing.ClientTLS(data)
	if err != nil {
		t.Fatal(err)
	}
	srv.TLS, err = pairing.ServerTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv.StartTLS()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	return wsURL, &websocket.Dialer{TLSClientConfig: cfg}, srv.Close
}

func dialTest(t *testing.T, wsURL string, dialer *websocket.Dialer) *websocket.Conn {
	t.Helper()
	conn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return conn
}

// Регрессия: clipboard_update с пустым hash раньше ронял сервер на msg.Hash[:8].
func TestServerSurvivesEmptyHash(t *testing.T) {
	wsURL, dialer, stop := newTestServer(t)
	defer stop()

	victim := dialTest(t, wsURL, dialer)
	defer victim.Close()

	attacker := dialTest(t, wsURL, dialer)
	defer attacker.Close()

	// Сообщение без hash и без content.
	bad := protocol.Message{
		Type:      protocol.TypeClipboardUpdate,
		ClientID:  "attacker",
		Timestamp: time.Now().Unix(),
	}
	data, _ := bad.ToJSON()
	if err := attacker.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("write bad message: %v", err)
	}

	// Даём серверу шанс упасть.
	time.Sleep(100 * time.Millisecond)

	// Сервер жив: нормальное сообщение от victim долетает до attacker.
	good := protocol.NewMessage(protocol.TypeClipboardUpdate, "victim", "hello world")
	gdata, _ := good.ToJSON()
	if err := victim.WriteMessage(websocket.TextMessage, gdata); err != nil {
		t.Fatalf("write good message: %v", err)
	}

	attacker.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		_, raw, err := attacker.ReadMessage()
		if err != nil {
			t.Fatalf("server did not relay after bad message (dead?): %v", err)
		}
		msg, err := protocol.FromJSON(raw)
		if err != nil {
			continue
		}
		if msg.Type == protocol.TypeClipboardUpdate && msg.Content == "hello world" {
			return // успех
		}
	}
}

func TestHubIgnoresRepliesAfterDisconnect(t *testing.T) {
	h := NewHub()
	c := &Client{Send: make(chan []byte, 1)}
	h.handle(hubEvent{client: c})
	reply := hubEvent{client: c, message: protocol.NewMessage(protocol.TypeServerAck, "server", "connected")}
	h.handle(reply)
	h.handle(reply) // queue is full, evict the slow reader
	h.handle(reply) // its reader can still have submitted a reply
	h.handle(hubEvent{client: c, leave: true})
	if h.ClientCount() != 0 {
		t.Fatal("disconnected client still registered")
	}
}
