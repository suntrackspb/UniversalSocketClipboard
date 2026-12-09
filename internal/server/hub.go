package server

import (
	"log"
	"sync/atomic"

	"github.com/denisuvarov/openwrt-clipboard/internal/protocol"
)

type Client struct {
	ID         string
	Hub        *Hub
	Conn       *WebSocketConn
	Send       chan []byte
	ackUpdates bool // owned by the hub
}

// All events for a connection share one FIFO, including registration and teardown.
type hubEvent struct {
	client  *Client
	message *protocol.Message
	leave   bool
}

type Hub struct {
	events        chan hubEvent
	clients       map[*Client]bool
	count         atomic.Int32
	lastClipboard *protocol.Message
}

func NewHub() *Hub {
	return &Hub{events: make(chan hubEvent, 256), clients: make(map[*Client]bool)}
}

func (h *Hub) Run() {
	for event := range h.events {
		h.handle(event)
	}
}

func (h *Hub) handle(e hubEvent) {
	c := e.client
	switch {
	case e.leave:
		h.remove(c)
	case e.message == nil:
		if len(h.clients) >= protocol.MaxClients {
			close(c.Send)
			return
		}
		h.clients[c] = true
		h.count.Add(1)
		if h.lastClipboard != nil {
			data, _ := h.lastClipboard.ToJSON()
			h.enqueue(c, data)
		}
	case !h.clients[c]:
		return
	case e.message.Type == protocol.TypeClipboardUpdate:
		if c.ackUpdates {
			ack := protocol.NewMessage(protocol.TypeClipboardAck, "server", "")
			ack.Hash = e.message.Hash
			data, _ := ack.ToJSON()
			h.enqueue(c, data)
		}
		// Deduplicate against the current shared state, including interleaved copies.
		if h.lastClipboard != nil && h.lastClipboard.Content == e.message.Content {
			return
		}
		h.lastClipboard = e.message
		data, _ := e.message.ToJSON()
		for peer := range h.clients {
			if peer != c {
				h.enqueue(peer, data)
			}
		}
	default:
		if e.message.Type == protocol.TypeServerAck {
			c.ackUpdates = e.message.AckUpdates
		}
		data, _ := e.message.ToJSON()
		h.enqueue(c, data)
	}
}

func (h *Hub) enqueue(c *Client, data []byte) {
	select {
	case c.Send <- data:
	default:
		log.Printf("Disconnecting slow client %s", c.ID)
		h.remove(c)
	}
}

func (h *Hub) remove(c *Client) {
	if h.clients[c] {
		delete(h.clients, c)
		h.count.Add(-1)
		close(c.Send)
		if c.Conn != nil {
			c.Conn.Close()
		}
	}
}

func (h *Hub) ClientCount() int {
	return int(h.count.Load())
}
