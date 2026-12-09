package client

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/denisuvarov/openwrt-clipboard/internal/protocol"
	"github.com/gorilla/websocket"
)

const writeWait = 10 * time.Second

type WSClient struct {
	serverURL, clientID string
	debug               bool
	reconnectDelay      time.Duration
	ctx                 context.Context
	cancel              context.CancelFunc
	wg                  sync.WaitGroup

	mu          sync.Mutex
	conn        *websocket.Conn
	pending     *protocol.Message
	inFlight    *protocol.Message
	connected   bool
	retrying    bool
	lastSent    time.Time
	wake        chan struct{}
	receiveChan chan *protocol.Message

	// Installed before Start. A session applies incoming messages in wire order.
	onClipboard       func(content string, snapshot bool)
	skipFirstSnapshot bool
}

func NewWSClient(serverURL, clientID string, debug bool) *WSClient {
	ctx, cancel := context.WithCancel(context.Background())
	return &WSClient{serverURL: serverURL, clientID: clientID, debug: debug,
		ctx: ctx, cancel: cancel, reconnectDelay: 5 * time.Second,
		wake: make(chan struct{}, 1), receiveChan: make(chan *protocol.Message, 10)}
}

func (c *WSClient) Start() {
	c.wg.Add(1)
	go c.run()
}

func (c *WSClient) run() {
	defer c.wg.Done()
	defer close(c.receiveChan)
	for c.ctx.Err() == nil {
		conn, _, err := websocket.DefaultDialer.DialContext(c.ctx, c.serverURL, nil)
		if err == nil {
			c.mu.Lock()
			c.conn = conn
			c.mu.Unlock()
			// Cancellation also interrupts a handshake or read already in progress.
			stop := context.AfterFunc(c.ctx, func() { conn.Close() })
			err = c.serveConn(conn)
			stop()
			conn.Close()
			c.mu.Lock()
			c.conn = nil
			c.inFlight = nil
			c.connected = false
			c.mu.Unlock()
		}
		c.mu.Lock()
		c.retrying = true
		c.mu.Unlock()
		if err != nil && c.debug {
			log.Printf("Clipboard connection: %v", err)
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(c.reconnectDelay):
		}
	}
}

// The server sends its initial snapshot before acknowledging our hello. Resolve
// the snapshot before enabling the writer so an offline copy always takes priority.
func (c *WSClient) serveConn(conn *websocket.Conn) error {
	hello := protocol.NewMessage(protocol.TypeClientHello, c.clientID, "")
	hello.AckUpdates = true
	if err := writeJSON(conn, hello); err != nil {
		return err
	}
	conn.SetReadDeadline(time.Now().Add(writeWait))
	var snapshot *protocol.Message
	var ackUpdates bool
	for {
		var m protocol.Message
		if err := conn.ReadJSON(&m); err != nil {
			return err
		}
		switch m.Type {
		case protocol.TypeClipboardUpdate:
			snapshot = &m
		case protocol.TypeServerAck:
			ackUpdates = m.AckUpdates
		}
		if m.Type == protocol.TypeServerAck {
			break
		}
	}
	if snapshot != nil && !c.skipFirstSnapshot && (c.onClipboard != nil || !c.hasPending()) {
		c.deliver(snapshot, true)
	}
	c.skipFirstSnapshot = false
	c.mu.Lock()
	c.connected = true
	c.mu.Unlock()

	refresh := func(string) error { return conn.SetReadDeadline(time.Now().Add(2*protocol.PingInterval + writeWait)) }
	refresh("")
	conn.SetPongHandler(refresh)
	stopped := make(chan struct{})
	writerDone := make(chan struct{})

	go func() {
		defer close(writerDone)
		defer conn.Close()
		c.writeLoop(conn, stopped, ackUpdates)
	}()
	defer func() { close(stopped); conn.Close(); <-writerDone }()
	for {
		var m protocol.Message
		if err := conn.ReadJSON(&m); err != nil {
			return err
		}
		switch {
		case m.Type == protocol.TypeClipboardAck:
			c.mu.Lock()
			if c.inFlight != nil && c.inFlight.Hash == m.Hash {
				c.sentLocked(c.inFlight)
			}
			c.mu.Unlock()
			c.notifyWriter()
		case ackUpdates && m.Type == protocol.TypeClipboardUpdate && c.hasPending():
			// This update precedes acceptance of our local copy in the hub's order.
		default:
			c.deliver(&m, false)
		}
	}
}

func (c *WSClient) deliver(m *protocol.Message, snapshot bool) {
	if c.debug {
		log.Printf("Received %s from %s (%d bytes)", m.Type, m.ClientID, len(m.Content))
	}
	if c.onClipboard != nil {
		if m.Type == protocol.TypeClipboardUpdate && m.ClientID != c.clientID {
			c.onClipboard(m.Content, snapshot)
		}
		return
	}
	select {
	case c.receiveChan <- m:
	case <-c.ctx.Done():
	}
}

func writeJSON(conn *websocket.Conn, m *protocol.Message) error {
	conn.SetWriteDeadline(time.Now().Add(writeWait))
	return conn.WriteJSON(m)
}

func (c *WSClient) writeLoop(conn *websocket.Conn, stopped <-chan struct{}, ackUpdates bool) {
	tick := time.NewTicker(protocol.PingInterval)
	defer tick.Stop()
	for {
		c.mu.Lock()
		var msg *protocol.Message
		if c.inFlight == nil {
			msg = c.pending
			c.inFlight = msg
		}
		c.mu.Unlock()
		if msg != nil {
			if err := writeJSON(conn, msg); err != nil {
				return
			}
			if !ackUpdates {
				c.mu.Lock()
				c.sentLocked(msg)
				c.mu.Unlock()
				continue
			}
		}
		select {
		case <-stopped:
			return
		case <-c.ctx.Done():
			return
		case <-c.wake:
		case <-tick.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)); err != nil {
				return
			}
		}
	}
}

func (c *WSClient) sentLocked(m *protocol.Message) {
	if c.pending == m {
		c.pending = nil
	}
	c.inFlight = nil
	c.lastSent = time.Now()
}

func (c *WSClient) hasPending() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pending != nil
}

func (c *WSClient) SendClipboard(content string) {
	msg := protocol.NewMessage(protocol.TypeClipboardUpdate, c.clientID, content)
	c.mu.Lock()
	c.pending = msg
	c.mu.Unlock()
	c.notifyWriter()
}

func (c *WSClient) notifyWriter() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *WSClient) ReceiveChan() <-chan *protocol.Message { return c.receiveChan }

func (c *WSClient) Close() error {
	c.cancel()
	c.wg.Wait()
	return nil
}
