package client

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denisuvarov/openwrt-clipboard/internal/protocol"
	"github.com/gorilla/websocket"
)

var testUpgrader = websocket.Upgrader{
	CheckOrigin: func(*http.Request) bool { return true },
}

// currentConn - тестовый доступ к активному соединению под мьютексом.
func (c *WSClient) currentConn() *websocket.Conn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn
}

// echoServer отражает каждое входящее clipboard_update обратно с
// ClientID "server". Первые failN подключений рвёт сразу после апгрейда
// (эмуляция недоступного сервера).
type echoServer struct {
	mu       sync.Mutex
	received []string
	conns    int32
	failN    int32
}

func (e *echoServer) handler(w http.ResponseWriter, r *http.Request) {
	conn, err := testUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	n := atomic.AddInt32(&e.conns, 1)
	if n <= atomic.LoadInt32(&e.failN) {
		conn.Close()
		return
	}
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		msg, err := protocol.FromJSON(data)
		if err != nil {
			continue
		}
		if msg.Type == protocol.TypeClientHello {
			if err := conn.WriteJSON(protocol.NewMessage(protocol.TypeServerAck, "server", "connected")); err != nil {
				return
			}
			continue
		}
		if msg.Type != protocol.TypeClipboardUpdate {
			continue
		}
		e.mu.Lock()
		e.received = append(e.received, msg.Content)
		e.mu.Unlock()

		reply := protocol.NewMessage(protocol.TypeClipboardUpdate, "server", "echo:"+msg.Content)
		rdata, _ := reply.ToJSON()
		if err := conn.WriteMessage(websocket.TextMessage, rdata); err != nil {
			return
		}
	}
}

func (e *echoServer) got(content string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.received {
		if c == content {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", d)
}

// sendUntilGot повторяет отправку, пока сервер не подтвердит приём.
// Отправка во время обрыва/реконнекта может потеряться (устаревший буфер
// не критичен), поэтому проверяем именно повторяемость доставки.
func sendUntilGot(t *testing.T, c *WSClient, es *echoServer, content string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		c.SendClipboard(content)
		if es.got(content) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("server never received %q within %v", content, d)
}

func recvContent(t *testing.T, ch <-chan *protocol.Message, want string, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case msg := <-ch:
			if msg.Type == protocol.TypeClipboardUpdate && msg.Content == want {
				return
			}
		case <-deadline:
			t.Fatalf("did not receive %q within %v", want, d)
		}
	}
}

// Полный цикл после разрыва: обе помпы (чтение и запись) должны ожить.
func TestReconnectRestoresBothDirections(t *testing.T) {
	es := &echoServer{}
	srv := httptest.NewTLSServer(http.HandlerFunc(es.handler))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	c := NewWSClient(wsURL, "tester", false, testTLS(srv))
	c.reconnectDelay = 50 * time.Millisecond
	c.Start()
	defer c.Close()

	// До разрыва: обе стороны работают.
	waitFor(t, 5*time.Second, func() bool { return c.currentConn() != nil })
	sendUntilGot(t, c, es, "before", 5*time.Second)
	recvContent(t, c.ReceiveChan(), "echo:before", 5*time.Second)

	// Рвём соединение со стороны сервера.
	if conn := c.currentConn(); conn != nil {
		conn.Close()
	}

	// После реконнекта: отправка (writePump) и приём (readPump) снова живы.
	waitFor(t, 5*time.Second, func() bool { return c.currentConn() != nil })
	sendUntilGot(t, c, es, "after", 5*time.Second)
	recvContent(t, c.ReceiveChan(), "echo:after", 5*time.Second)
}

// Первые попытки подключения проваливаются - клиент не сдаётся и в итоге синхронизирует.
func TestRetriesUntilServerAccepts(t *testing.T) {
	es := &echoServer{failN: 3}
	srv := httptest.NewTLSServer(http.HandlerFunc(es.handler))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	c := NewWSClient(wsURL, "tester", false, testTLS(srv))
	c.reconnectDelay = 50 * time.Millisecond
	c.Start()
	defer c.Close()

	sendUntilGot(t, c, es, "hi", 8*time.Second)
	if got := atomic.LoadInt32(&es.conns); got <= 3 {
		t.Fatalf("expected to get past the 3 failing connections, conns=%d", got)
	}
}

// Close останавливает супервайзер: новых подключений после Close нет.
func TestCloseStopsSupervisor(t *testing.T) {
	es := &echoServer{}
	srv := httptest.NewTLSServer(http.HandlerFunc(es.handler))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	c := NewWSClient(wsURL, "tester", false, testTLS(srv))
	c.reconnectDelay = 20 * time.Millisecond
	c.Start()
	waitFor(t, 5*time.Second, func() bool { return c.currentConn() != nil })

	c.Close()
	time.Sleep(100 * time.Millisecond)
	before := atomic.LoadInt32(&es.conns)
	time.Sleep(200 * time.Millisecond)
	if after := atomic.LoadInt32(&es.conns); after != before {
		t.Fatalf("supervisor kept reconnecting after Close: %d -> %d", before, after)
	}
}

func testTLS(srv *httptest.Server) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}
}
