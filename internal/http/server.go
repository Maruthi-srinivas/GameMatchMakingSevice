package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"bematchservice/internal/matchmaking"
	"bematchservice/internal/repository"
)

type Server struct {
	svc *matchmaking.Service
	log *slog.Logger
}

func New(svc *matchmaking.Service, log *slog.Logger) http.Handler {
	s := &Server{svc: svc, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("POST /matchmaking/join", s.join)
	mux.HandleFunc("POST /matchmaking/leave", s.leave)
	mux.HandleFunc("GET /matchmaking/status", s.status)
	mux.HandleFunc("GET /matches/{matchId}", s.getMatch)
	mux.HandleFunc("GET /players/{playerId}", s.getPlayer)
	return withJSON(withLog(log, mux))
}

type playerBody struct {
	PlayerID string `json:"player_id"`
	GameMode string `json:"game_mode"`
	Region   string `json:"region"`
}

type statusResponse struct {
	PlayerID string `json:"player_id"`
	Status   string `json:"status"`
	GameMode string `json:"game_mode,omitempty"`
	Region   string `json:"region,omitempty"`
	MatchID  string `json:"match_id,omitempty"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	var body playerBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body: "+err.Error())
		return
	}
	playerID, err := uuid.Parse(strings.TrimSpace(body.PlayerID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "player_id must be a UUID")
		return
	}
	mode := strings.TrimSpace(body.GameMode)
	region := strings.TrimSpace(body.Region)
	if mode == "" || region == "" {
		writeError(w, http.StatusBadRequest, "game_mode and region are required")
		return
	}

	st, err := s.svc.Join(r.Context(), playerID, mode, region)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toStatusResponse(st))
}

func (s *Server) leave(w http.ResponseWriter, r *http.Request) {
	var body playerBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body: "+err.Error())
		return
	}
	playerID, err := uuid.Parse(strings.TrimSpace(body.PlayerID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "player_id must be a UUID")
		return
	}

	st, err := s.svc.Leave(r.Context(), playerID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toStatusResponse(st))
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("player_id"))
	playerID, err := uuid.Parse(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "player_id query parameter must be a UUID")
		return
	}

	st, err := s.svc.Status(r.Context(), playerID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toStatusResponse(st))
}

func (s *Server) getPlayer(w http.ResponseWriter, r *http.Request) {
	playerID, err := uuid.Parse(r.PathValue("playerId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "playerId must be a UUID")
		return
	}
	p, err := s.svc.GetPlayer(r.Context(), playerID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":         p.ID.String(),
		"username":   p.Username,
		"rating":     p.Rating,
		"region":     p.Region,
		"created_at": p.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
}

func (s *Server) getMatch(w http.ResponseWriter, r *http.Request) {
	matchID, err := uuid.Parse(r.PathValue("matchId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "matchId must be a UUID")
		return
	}
	m, err := s.svc.GetMatch(r.Context(), matchID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}

	teams := map[int][]map[string]any{
		1: {},
		2: {},
	}
	for _, p := range m.Players {
		entry := map[string]any{
			"player_id":        p.PlayerID.String(),
			"username":         p.Username,
			"rating_at_match":  p.RatingAtMatch,
		}
		teams[p.Team] = append(teams[p.Team], entry)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":         m.ID.String(),
		"game_mode":  m.GameMode,
		"region":     m.Region,
		"status":     m.Status,
		"created_at": m.CreatedAt.UTC().Format(time.RFC3339Nano),
		"teams": []map[string]any{
			{"team": 1, "players": teams[1]},
			{"team": 2, "players": teams[2]},
		},
	})
}

func (s *Server) writeSvcError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, matchmaking.ErrPlayerNotFound), errors.Is(err, repository.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, matchmaking.ErrConflict):
		writeError(w, http.StatusConflict, "player already queued or matched")
	default:
		s.log.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func toStatusResponse(st matchmaking.Status) statusResponse {
	resp := statusResponse{
		PlayerID: st.PlayerID.String(),
		Status:   st.Status,
		GameMode: st.Mode,
		Region:   st.Region,
	}
	if st.MatchID != uuid.Nil {
		resp.MatchID = st.MatchID.String()
	}
	return resp
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return errors.New("empty body")
	}
	return json.Unmarshal(data, dst)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorResponse{Error: msg})
}

func withJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		next.ServeHTTP(w, r)
	})
}

func withLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}
