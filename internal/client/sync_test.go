package client

import (
	"errors"
	"fmt"
	"github.com/denisuvarov/openwrt-clipboard/internal/pairing"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denisuvarov/openwrt-clipboard/internal/protocol"
	"github.com/denisuvarov/openwrt-clipboard/internal/server"
)

func TestFailedClipboardWritePreservesBaseline(t *testing.T) {
	m := NewClipboardMonitor(false, func(content string) { t.Errorf("unexpected outgoing copy %q", content) })
	m.read = func() (string, error) { return "local", nil }
	m.write = func(string) error { return errors.New("busy") }
	m.checkClipboard()
	m.apply("remote", false, nil)
	if m.lastError == nil || !m.lastReceived.IsZero() {
		t.Fatal("failed write recorded as received")
	}
	var actual string
	m.write = func(content string) error { actual = content; return nil }
	m.checkClipboard()
	if actual != "remote" || m.lastError != nil || m.lastReceived.IsZero() {
		t.Fatal("clipboard did not recover from the failed write")
	}
}

func TestSnapshotChecksForUnobservedLocalCopy(t *testing.T) {
	value := "before"
	var pending string
	m := NewClipboardMonitor(false, func(text string) { pending = text })
	m.read = func() (string, error) { return value, nil }
	m.write = func(text string) error { value = text; return nil }
	m.checkClipboard()
	value = "offline"
	m.apply("snapshot", true, func() bool { return pending != "" })
	if value != "offline" || pending != value {
		t.Fatalf("local=%q pending=%q", value, pending)
	}
}

func TestOfflineCopyWinsOnReconnection(t *testing.T) {
	hub := server.NewHub()
	go hub.Run()
	var offline atomic.Bool
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/laptop" && offline.Load() {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		server.HandleWebSocket(hub, w, r)
	}))
	dir := t.TempDir()
	if err := pairing.Init(dir, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	serverTLS, err := pairing.ServerTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv.TLS = serverTLS
	srv.StartTLS()
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	newPeer := func(path string) *WSClient {
		profile := filepath.Join(dir, strings.TrimPrefix(path, "/")+".clipprofile")
		if err := pairing.Issue(dir, profile); err != nil {
			t.Fatal(err)
		}
		creds, err := LoadProfile(profile)
		if err != nil {
			t.Fatal(err)
		}
		c := NewWSClient(url+path, path, false, creds)
		c.reconnectDelay = 10 * time.Millisecond
		c.Start()
		t.Cleanup(func() { c.Close() })
		return c
	}
	desktop, laptop := newPeer("/desktop"), newPeer("/laptop")
	desktop.SendClipboard("server snapshot")
	recvContent(t, laptop.ReceiveChan(), "server snapshot", 3*time.Second)
	offline.Store(true)
	laptop.currentConn().Close()
	waitFor(t, 3*time.Second, func() bool { return laptop.currentConn() == nil })
	for i := 0; i < 20; i++ {
		laptop.SendClipboard(fmt.Sprint(i))
	}
	offline.Store(false)
	select {
	case m := <-desktop.ReceiveChan():
		if m.Content != "19" {
			t.Fatalf("replayed stale copy %q", m.Content)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("offline copy not delivered")
	}
	waitFor(t, 3*time.Second, func() bool { return !laptop.hasPending() })
	select {
	case m := <-laptop.ReceiveChan():
		t.Fatalf("local clipboard would be overwritten by %q", m.Content)
	default:
	}
	// Reconnect without local changes. The peer must now accept the snapshot.
	offline.Store(true)
	laptop.currentConn().Close()
	waitFor(t, 3*time.Second, func() bool { return laptop.currentConn() == nil && hub.ClientCount() == 1 })
	desktop.SendClipboard("new shared copy")
	waitFor(t, 3*time.Second, func() bool { return !desktop.hasPending() })
	offline.Store(false)
	recvContent(t, laptop.ReceiveChan(), "new shared copy", 3*time.Second)
}

func TestResumeKeepsPausedClipboardLocal(t *testing.T) {
	es := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var hello protocol.Message
		if conn.ReadJSON(&hello) != nil {
			return
		}
		conn.WriteJSON(protocol.NewMessage(protocol.TypeClipboardUpdate, "peer", "paused snapshot"))
		conn.WriteJSON(protocol.NewMessage(protocol.TypeServerAck, "server", "connected"))
		conn.WriteJSON(protocol.NewMessage(protocol.TypeClipboardUpdate, "peer", "live"))
		_, _, _ = conn.ReadMessage()
	}))
	defer es.Close()
	c := NewWSClient("ws"+strings.TrimPrefix(es.URL, "http"), "laptop", false, testTLS(es))
	c.skipFirstSnapshot = true
	c.Start()
	defer c.Close()
	select {
	case m := <-c.ReceiveChan():
		if m.Content != "live" {
			t.Fatal(m.Content)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no live update after resume")
	}
}

func TestLostAcknowledgementRetriesLatestCopy(t *testing.T) {
	first := make(chan string, 1)
	retried := make(chan string, 1)
	drop := make(chan struct{})
	var attempts atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var hello, update protocol.Message
		if conn.ReadJSON(&hello) != nil {
			return
		}
		ack := protocol.NewMessage(protocol.TypeServerAck, "server", "connected")
		ack.AckUpdates = true
		if conn.WriteJSON(ack) != nil || conn.ReadJSON(&update) != nil {
			return
		}
		if attempts.Add(1) == 1 {
			first <- update.Content
			<-drop
			return
		}
		receipt := protocol.NewMessage(protocol.TypeClipboardAck, "server", "")
		receipt.Hash = update.Hash
		if conn.WriteJSON(receipt) != nil {
			return
		}
		retried <- update.Content
		conn.ReadMessage()
	}))
	defer srv.Close()
	c := NewWSClient("ws"+strings.TrimPrefix(srv.URL, "http"), "client", false, testTLS(srv))
	c.reconnectDelay = 10 * time.Millisecond
	c.Start()
	defer c.Close()
	c.SendClipboard("first")
	select {
	case <-first:
	case <-time.After(3 * time.Second):
		close(drop)
		t.Fatal("initial write missing")
	}
	c.SendClipboard("newer")
	close(drop)
	select {
	case got := <-retried:
		if got != "newer" {
			t.Fatalf("resent %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("unacknowledged copy not retried")
	}
	waitFor(t, 3*time.Second, func() bool { return !c.hasPending() })
}
