package notification

import (
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const writeWait = 10 * time.Second

type client struct {
	playerID uuid.UUID
	conn     *websocket.Conn
	send     chan []byte
}

type Hub struct {
	mu         sync.RWMutex
	clients    map[uuid.UUID]map[*client]struct{}
	register   chan *client
	unregister chan *client
	outbound   chan []byte
	log        *slog.Logger
}

func NewHub(log *slog.Logger) *Hub {
	return &Hub{
		clients:    make(map[uuid.UUID]map[*client]struct{}),
		register:   make(chan *client),
		unregister: make(chan *client),
		outbound:   make(chan []byte, 64),
		log:        log,
	}
}

func (h *Hub) Run() {
	for {
		select {
		case c := <-h.register:
			h.mu.Lock()
			if h.clients[c.playerID] == nil {
				h.clients[c.playerID] = make(map[*client]struct{})
			}
			h.clients[c.playerID][c] = struct{}{}
			h.mu.Unlock()
		case c := <-h.unregister:
			h.mu.Lock()
			if conns, ok := h.clients[c.playerID]; ok {
				if _, exists := conns[c]; exists {
					delete(conns, c)
					close(c.send)
					if len(conns) == 0 {
						delete(h.clients, c.playerID)
					}
				}
			}
			h.mu.Unlock()
		}
	}
}

func (h *Hub) Register(playerID uuid.UUID, conn *websocket.Conn) *client {
	c := &client{
		playerID: playerID,
		conn:     conn,
		send:     make(chan []byte, 16),
	}
	h.register <- c
	go h.writePump(c)
	return c
}

func (h *Hub) Unregister(c *client) {
	if c == nil {
		return
	}
	h.unregister <- c
}

func (h *Hub) Dispatch(ev Event) {
	payload, err := json.Marshal(ev)
	if err != nil {
		h.log.Error("marshal event", "err", err)
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, idStr := range ev.Recipients() {
		id, err := uuid.Parse(idStr)
		if err != nil {
			continue
		}
		for c := range h.clients[id] {
			select {
			case c.send <- payload:
			default:
				h.log.Warn("dropping ws event", "player_id", idStr, "type", ev.Type)
			}
		}
	}
}

func (h *Hub) writePump(c *client) {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
