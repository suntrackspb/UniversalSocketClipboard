package client

import (
	"log"
	"net/url"
	"sync"
	"time"

	"github.com/denisuvarov/openwrt-clipboard/internal/protocol"
	"github.com/gorilla/websocket"
)

const (
	// writeWait - дедлайн на одну операцию записи в сокет
	writeWait = 10 * time.Second

	// defaultReconnectDelay - пауза между попытками переподключения
	defaultReconnectDelay = 5 * time.Second
)

// WSClient представляет WebSocket клиента.
//
// Внутри работает один супервайзер-цикл (run): он держит соединение,
// поднимает на каждое подключение пару помп чтения/записи и перезапускает
// их после разрыва. sendChan/receiveChan переживают реконнекты.
type WSClient struct {
	serverURL   string
	clientID    string
	sendChan    chan *protocol.Message
	receiveChan chan *protocol.Message
	debug       bool

	// reconnectDelay - пауза между попытками переподключения;
	// задаётся до Start(), далее только читается супервайзером.
	reconnectDelay time.Duration

	mu     sync.Mutex
	conn   *websocket.Conn
	closed bool
	done   chan struct{}
}

// NewWSClient создает нового WebSocket клиента
func NewWSClient(serverURL, clientID string, debug bool) *WSClient {
	return &WSClient{
		serverURL:      serverURL,
		clientID:       clientID,
		sendChan:       make(chan *protocol.Message, 10),
		receiveChan:    make(chan *protocol.Message, 10),
		debug:          debug,
		done:           make(chan struct{}),
		reconnectDelay: defaultReconnectDelay,
	}
}

// Start запускает супервайзер-цикл клиента (неблокирующе).
func (c *WSClient) Start() {
	go c.run()
}

// run - супервайзер: подключается, обслуживает соединение, переподключается.
func (c *WSClient) run() {
	for {
		if c.isClosed() {
			return
		}

		conn, err := c.dial()
		if err != nil {
			if c.debug {
				log.Printf("Connect failed: %v (retry in %v)", err, c.reconnectDelay)
			}
			if !c.sleep(c.reconnectDelay) {
				return
			}
			continue
		}

		c.setConn(conn)
		if c.debug {
			log.Printf("Connected to server")
		}

		// Приветствие отправляем до старта помп - здесь мы единственный писатель.
		if hello, mErr := protocol.NewMessage(protocol.TypeClientHello, c.clientID, "").ToJSON(); mErr == nil {
			conn.SetWriteDeadline(time.Now().Add(writeWait))
			if wErr := conn.WriteMessage(websocket.TextMessage, hello); wErr != nil && c.debug {
				log.Printf("Failed to send hello: %v", wErr)
			}
		}

		// Блокируется, пока это соединение живо.
		c.serveConn(conn)
		c.setConn(nil)

		if c.debug {
			log.Printf("Disconnected from server, will reconnect...")
		}
		if !c.sleep(c.reconnectDelay) {
			return
		}
	}
}

// dial устанавливает новое соединение.
func (c *WSClient) dial() (*websocket.Conn, error) {
	u, err := url.Parse(c.serverURL)
	if err != nil {
		return nil, err
	}
	if c.debug {
		log.Printf("Connecting to %s", u.String())
	}
	conn, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// serveConn поднимает помпы чтения и записи для одного соединения и ждёт,
// пока любая из них не завершится, после чего гасит вторую.
func (c *WSClient) serveConn(conn *websocket.Conn) {
	connDone := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(connDone) }) }

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		c.readPump(conn, stop)
	}()
	go func() {
		defer wg.Done()
		c.writePump(conn, connDone, stop)
	}()

	<-connDone
	conn.Close() // разблокирует ReadMessage и следующую запись
	wg.Wait()
}

// readPump читает сообщения от сервера в рамках одного соединения.
func (c *WSClient) readPump(conn *websocket.Conn, stop func()) {
	defer stop()

	for {
		_, messageData, err := conn.ReadMessage()
		if err != nil {
			if c.debug && websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("WebSocket read error: %v", err)
			}
			return
		}

		msg, err := protocol.FromJSON(messageData)
		if err != nil {
			if c.debug {
				log.Printf("Failed to parse message: %v", err)
			}
			continue
		}

		select {
		case c.receiveChan <- msg:
		default:
			if c.debug {
				log.Printf("Receive channel full, dropping message")
			}
		}
	}
}

// writePump отправляет сообщения и ping в рамках одного соединения.
func (c *WSClient) writePump(conn *websocket.Conn, connDone <-chan struct{}, stop func()) {
	defer stop()

	ticker := time.NewTicker(protocol.PingInterval)
	defer ticker.Stop()

	for {
		// Приоритет завершению: не вычитываем sendChan на мёртвое соединение.
		select {
		case <-connDone:
			return
		case <-c.done:
			return
		default:
		}

		select {
		case <-connDone:
			return
		case <-c.done:
			return
		case msg := <-c.sendChan:
			data, err := msg.ToJSON()
			if err != nil {
				if c.debug {
					log.Printf("Marshal error: %v", err)
				}
				continue
			}
			conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
				if c.debug {
					log.Printf("Send error: %v", err)
				}
				c.requeue(msg) // отправит следующая помпа после реконнекта
				return
			}
		case <-ticker.C:
			conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				if c.debug {
					log.Printf("Ping error: %v", err)
				}
				return
			}
		}
	}
}

// SendClipboard кладёт обновление буфера в очередь на отправку.
// Если соединения нет или очередь полна - обновление отбрасывается
// (устаревший буфер обмена не нужен).
func (c *WSClient) SendClipboard(content string) {
	msg := protocol.NewMessage(protocol.TypeClipboardUpdate, c.clientID, content)

	select {
	case c.sendChan <- msg:
		if c.debug {
			log.Printf("Queued clipboard update (hash: %.8s, size: %d bytes)", msg.Hash, len(content))
		}
	default:
		if c.debug {
			log.Printf("Send channel full, dropping clipboard update")
		}
	}
}

// ReceiveChan возвращает канал для получения сообщений
func (c *WSClient) ReceiveChan() <-chan *protocol.Message {
	return c.receiveChan
}

// requeue пытается неблокирующе вернуть сообщение в очередь на отправку.
func (c *WSClient) requeue(msg *protocol.Message) {
	select {
	case c.sendChan <- msg:
	default:
	}
}

// Close останавливает супервайзер и закрывает текущее соединение.
func (c *WSClient) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	close(c.done)
	conn := c.conn
	c.mu.Unlock()

	if conn != nil {
		return conn.Close()
	}
	return nil
}

func (c *WSClient) setConn(conn *websocket.Conn) {
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
}

func (c *WSClient) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// sleep ждёт d или досрочно возвращает false, если клиент закрыт.
func (c *WSClient) sleep(d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-c.done:
		return false
	}
}
