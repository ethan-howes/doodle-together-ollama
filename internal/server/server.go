package server

import (
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"time"

	"doodle-together/internal/history"

	"github.com/gorilla/websocket"
)

//go:embed static
var staticFiles embed.FS

const (
	maxMessageSize = 64 * 1024
	writeTimeout   = 10 * time.Second
	pingPeriod     = 30 * time.Second
)

// Server wires HTTP static assets and the WebSocket endpoint to a Hub.
type Server struct {
	hub     *Hub
	handler http.Handler
}

// New creates a Server with the given gameplay configuration.
func New(cfg Config) *Server {
	cfg = cfg.withDefaults()
	store, err := history.Open(cfg.DataFile)
	if err != nil {
		log.Printf("history: %v (continuing with empty history)", err)
	}
	h := newHub(cfg, store)

	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{
			CheckOrigin:     func(*http.Request) bool { return true },
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		c := &Client{
			hub:  h,
			conn: conn,
			send: make(chan []byte, 1024),
			done: make(chan struct{}),
		}
		go c.writePump()
		go c.readPump()
	})
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok\n"))
	})
	return &Server{hub: h, handler: mux}
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// Close stops the hub event loop.
func (s *Server) Close() {
	s.hub.close()
}

// Client is a single WebSocket connection.
type Client struct {
	hub      *Hub
	conn     *websocket.Conn
	send     chan []byte
	done     chan struct{}
	room     *Room
	playerID string
}

func (c *Client) enqueue(data []byte) {
	select {
	case c.send <- data:
	default:
		// Slow consumer: drop the connection rather than blocking the hub.
		_ = c.conn.Close()
	}
}

func (c *Client) readPump() {
	defer func() {
		_ = c.conn.Close()
		c.hub.enqueue(func() { c.hub.disconnect(c) })
		close(c.done)
	}()
	c.conn.SetReadLimit(maxMessageSize)
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg Incoming
		if err := json.Unmarshal(data, &msg); err != nil {
			c.hub.enqueue(func() { c.hub.sendError(c, "invalid JSON message") })
			continue
		}
		msgCopy := msg
		if !c.hub.enqueue(func() { c.hub.handleMessage(c, msgCopy) }) {
			return
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()
	for {
		select {
		case data := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				_ = c.conn.Close()
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				_ = c.conn.Close()
				return
			}
		case <-c.done:
			return
		}
	}
}
