package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func (s *Server) wsMatchmaking(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("player_id")
	playerID, err := uuid.Parse(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "player_id query parameter must be a UUID")
		return
	}
	if _, err := s.svc.GetPlayer(r.Context(), playerID); err != nil {
		s.writeSvcError(w, err)
		return
	}
	if s.hub == nil {
		writeError(w, http.StatusServiceUnavailable, "websocket unavailable")
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.log.Error("ws upgrade", "err", err)
		return
	}
	conn.SetReadLimit(512)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		if s.bus != nil {
			s.bus.SetPresence(context.Background(), playerID.String(), 90)
		}
		return nil
	})

	client := s.hub.Register(playerID, conn)
	if s.bus != nil {
		s.bus.SetPresence(r.Context(), playerID.String(), 90)
	}
	defer func() {
		s.hub.Unregister(client)
		if s.bus != nil {
			s.bus.ClearPresence(context.Background(), playerID.String())
		}
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}
