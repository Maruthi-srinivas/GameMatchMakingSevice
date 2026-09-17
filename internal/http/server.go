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

	"bematchservice/internal/match"
	"bematchservice/internal/matchmaking"
	"bematchservice/internal/notification"
	"bematchservice/internal/obs"
	"bematchservice/internal/party"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

type Server struct {
	svc   *matchmaking.Service
	hub   *notification.Hub
	bus   *notification.Bus
	q     *queue.Store
	log   *slog.Logger
}

func New(svc *matchmaking.Service, hub *notification.Hub, bus *notification.Bus, q *queue.Store, ready obs.Pingers, log *slog.Logger) http.Handler {
	s := &Server{svc: svc, hub: hub, bus: bus, q: q, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", obs.ReadyHandler(ready))
	mux.Handle("GET /metrics", obs.MetricsHandler())
	mux.HandleFunc("POST /matchmaking/join", s.join)
	mux.HandleFunc("POST /matchmaking/leave", s.leave)
	mux.HandleFunc("POST /matchmaking/return", s.returnToLobby)
	mux.HandleFunc("GET /matchmaking/status", s.status)
	mux.HandleFunc("GET /matches/{matchId}", s.getMatch)
	mux.HandleFunc("POST /matches/{matchId}/accept", s.acceptMatch)
	mux.HandleFunc("POST /matches/{matchId}/cancel", s.cancelMatch)
	mux.HandleFunc("POST /matches/{matchId}/complete", s.completeMatch)
	mux.HandleFunc("GET /players/{playerId}", s.getPlayer)
	mux.HandleFunc("GET /ws/matchmaking", s.wsMatchmaking)
	mux.HandleFunc("POST /parties", s.createParty)
	mux.HandleFunc("GET /parties/{partyId}", s.getParty)
	mux.HandleFunc("POST /parties/{partyId}/members", s.addPartyMember)
	mux.HandleFunc("DELETE /parties/{partyId}/members/{playerId}", s.removePartyMember)
	mux.HandleFunc("POST /parties/{partyId}/disband", s.disbandParty)
	return obs.WrapHTTP("api", log, mux)
}

type playerBody struct {
	PlayerID string `json:"player_id"`
	LeaderID string `json:"leader_id"`
	GameMode string `json:"game_mode"`
	Region   string `json:"region"`
}

type statusResponse struct {
	PlayerID         string `json:"player_id"`
	Status           string `json:"status"`
	GameMode         string `json:"game_mode,omitempty"`
	Region           string `json:"region,omitempty"`
	MatchID          string `json:"match_id,omitempty"`
	PartyID          string `json:"party_id,omitempty"`
	MatchStatus      string `json:"match_status,omitempty"`
	ServerID         string `json:"server_id,omitempty"`
	ServerHost       string `json:"server_host,omitempty"`
	ServerPort       int    `json:"server_port,omitempty"`
	ConnectionToken  string `json:"connection_token,omitempty"`
	AcceptDeadlineAt string `json:"accept_deadline_at,omitempty"`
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

	s.respondIdempotent(w, r, "join", playerID.String(), mode, region, func() (int, any) {
		st, err := s.svc.Join(r.Context(), playerID, mode, region)
		if err != nil {
			return s.svcStatus(err)
		}
		return http.StatusOK, toStatusResponse(st)
	})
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

	s.respondIdempotent(w, r, "leave", playerID.String(), "", "", func() (int, any) {
		st, err := s.svc.Leave(r.Context(), playerID)
		if err != nil {
			return s.svcStatus(err)
		}
		return http.StatusOK, toStatusResponse(st)
	})
}

func (s *Server) returnToLobby(w http.ResponseWriter, r *http.Request) {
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

	st, err := s.svc.ReturnToLobby(r.Context(), playerID)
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
		"latency_ms": p.LatencyMs,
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
	writeJSON(w, http.StatusOK, matchJSON(m))
}

func (s *Server) acceptMatch(w http.ResponseWriter, r *http.Request) {
	matchID, err := uuid.Parse(r.PathValue("matchId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "matchId must be a UUID")
		return
	}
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
	m, err := s.svc.AcceptMatch(r.Context(), matchID, playerID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, matchJSON(m))
}

func (s *Server) cancelMatch(w http.ResponseWriter, r *http.Request) {
	matchID, err := uuid.Parse(r.PathValue("matchId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "matchId must be a UUID")
		return
	}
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
	m, err := s.svc.CancelMatch(r.Context(), matchID, playerID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, matchJSON(m))
}

func (s *Server) completeMatch(w http.ResponseWriter, r *http.Request) {
	matchID, err := uuid.Parse(r.PathValue("matchId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "matchId must be a UUID")
		return
	}
	var body struct {
		WinnerTeam int `json:"winner_team"`
	}
	if err := decodeJSON(r, &body); err != nil && err.Error() != "empty body" {
		writeError(w, http.StatusBadRequest, "invalid json body: "+err.Error())
		return
	}
	m, err := s.svc.CompleteMatch(r.Context(), matchID, body.WinnerTeam)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, matchJSON(m))
}

func (s *Server) createParty(w http.ResponseWriter, r *http.Request) {
	var body playerBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body: "+err.Error())
		return
	}
	leaderID, err := uuid.Parse(strings.TrimSpace(firstNonEmpty(body.LeaderID, body.PlayerID)))
	if err != nil {
		writeError(w, http.StatusBadRequest, "leader_id must be a UUID")
		return
	}
	p, err := s.svc.CreateParty(r.Context(), leaderID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, partyJSON(p))
}

func (s *Server) getParty(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("partyId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "partyId must be a UUID")
		return
	}
	p, err := s.svc.GetParty(r.Context(), id)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, partyJSON(p))
}

func (s *Server) addPartyMember(w http.ResponseWriter, r *http.Request) {
	partyID, err := uuid.Parse(r.PathValue("partyId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "partyId must be a UUID")
		return
	}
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
	p, err := s.svc.AddPartyMember(r.Context(), partyID, playerID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, partyJSON(p))
}

func (s *Server) removePartyMember(w http.ResponseWriter, r *http.Request) {
	partyID, err := uuid.Parse(r.PathValue("partyId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "partyId must be a UUID")
		return
	}
	memberID, err := uuid.Parse(r.PathValue("playerId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "playerId must be a UUID")
		return
	}
	actorRaw := strings.TrimSpace(r.URL.Query().Get("actor_id"))
	if actorRaw == "" {
		actorRaw = memberID.String()
	}
	actorID, err := uuid.Parse(actorRaw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "actor_id must be a UUID")
		return
	}
	p, err := s.svc.RemovePartyMember(r.Context(), partyID, actorID, memberID)
	if err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, partyJSON(p))
}

func (s *Server) disbandParty(w http.ResponseWriter, r *http.Request) {
	partyID, err := uuid.Parse(r.PathValue("partyId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "partyId must be a UUID")
		return
	}
	var body playerBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body: "+err.Error())
		return
	}
	leaderID, err := uuid.Parse(strings.TrimSpace(firstNonEmpty(body.LeaderID, body.PlayerID)))
	if err != nil {
		writeError(w, http.StatusBadRequest, "leader_id must be a UUID")
		return
	}
	if err := s.svc.DisbandParty(r.Context(), partyID, leaderID); err != nil {
		s.writeSvcError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "DISBANDED", "id": partyID.String()})
}

func (s *Server) writeSvcError(w http.ResponseWriter, err error) {
	status, body := s.svcStatus(err)
	writeJSON(w, status, body)
}

func (s *Server) svcStatus(err error) (int, any) {
	switch {
	case errors.Is(err, matchmaking.ErrPlayerNotFound), errors.Is(err, matchmaking.ErrPartyNotFound), errors.Is(err, repository.ErrNotFound):
		return http.StatusNotFound, errorResponse{Error: "not found"}
	case errors.Is(err, matchmaking.ErrConflict), errors.Is(err, matchmaking.ErrMatchNotReady), errors.Is(err, repository.ErrConflict):
		return http.StatusConflict, errorResponse{Error: err.Error()}
	case errors.Is(err, matchmaking.ErrNotInMatch):
		return http.StatusNotFound, errorResponse{Error: "player is not in this match"}
	case errors.Is(err, matchmaking.ErrIdempotencyConflict):
		return http.StatusConflict, errorResponse{Error: "idempotency key reused with a different request"}
	case errors.Is(err, matchmaking.ErrStillQueued):
		return http.StatusConflict, errorResponse{Error: "player is queued; use leave instead"}
	case errors.Is(err, matchmaking.ErrAlreadyInParty):
		return http.StatusConflict, errorResponse{Error: "player already in a party"}
	case errors.Is(err, matchmaking.ErrPartyFull):
		return http.StatusConflict, errorResponse{Error: "party is full"}
	case errors.Is(err, matchmaking.ErrPartyTooLarge):
		return http.StatusBadRequest, errorResponse{Error: "party larger than 5 cannot queue"}
	case errors.Is(err, matchmaking.ErrPartyNotOpen):
		return http.StatusConflict, errorResponse{Error: "party is not open"}
	case errors.Is(err, matchmaking.ErrNotLeader):
		return http.StatusConflict, errorResponse{Error: "only the party leader can perform this action"}
	case errors.Is(err, matchmaking.ErrMemberCannotLeave):
		return http.StatusConflict, errorResponse{Error: "party members cannot leave the queue independently"}
	case errors.Is(err, matchmaking.ErrMemberCannotJoin):
		return http.StatusConflict, errorResponse{Error: "party members must be queued by the leader"}
	default:
		s.log.Error("request failed", "err", err)
		return http.StatusInternalServerError, errorResponse{Error: "internal error"}
	}
}

func (s *Server) respondIdempotent(w http.ResponseWriter, r *http.Request, op, playerID, mode, region string, next func() (int, any)) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || s.q == nil {
		status, body := next()
		writeJSON(w, status, body)
		return
	}
	if len(key) > 128 {
		writeError(w, http.StatusBadRequest, "Idempotency-Key is too long")
		return
	}

	rec, ok, err := s.q.IdemGet(r.Context(), key)
	if err != nil {
		s.log.Error("idempotency get failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if ok {
		if rec.Op != op || rec.PlayerID != playerID || rec.Mode != mode || rec.Region != region {
			writeError(w, http.StatusConflict, "idempotency key reused with a different request")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rec.Status)
		if len(rec.Body) > 0 {
			_, _ = w.Write(rec.Body)
			if rec.Body[len(rec.Body)-1] != '\n' {
				_, _ = w.Write([]byte{'\n'})
			}
		}
		return
	}

	status, body := next()
	payload, err := json.Marshal(body)
	if err != nil {
		writeJSON(w, status, body)
		return
	}
	_ = s.q.IdemSet(r.Context(), key, queue.IdempotencyRecord{
		Op:       op,
		PlayerID: playerID,
		Mode:     mode,
		Region:   region,
		Status:   status,
		Body:     payload,
	})
	writeJSON(w, status, body)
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
	if st.PartyID != uuid.Nil {
		resp.PartyID = st.PartyID.String()
	}
	resp.MatchStatus = st.MatchStatus
	resp.ServerID = st.ServerID
	resp.ServerHost = st.ServerHost
	resp.ServerPort = st.ServerPort
	resp.ConnectionToken = st.ConnectionToken
	if st.AcceptDeadlineAt != nil {
		resp.AcceptDeadlineAt = st.AcceptDeadlineAt.UTC().Format(time.RFC3339Nano)
	}
	return resp
}

func matchJSON(m match.Match) map[string]any {
	teams := map[int][]map[string]any{1: {}, 2: {}}
	sum := map[int]int{1: 0, 2: 0}
	for _, p := range m.Players {
		entry := map[string]any{
			"player_id":       p.PlayerID.String(),
			"username":        p.Username,
			"rating_at_match": p.RatingAtMatch,
			"accepted":        p.Accepted,
		}
		teams[p.Team] = append(teams[p.Team], entry)
		sum[p.Team] += p.RatingAtMatch
	}
	avg := func(team int) int {
		n := len(teams[team])
		if n == 0 {
			return 0
		}
		return sum[team] / n
	}
	changes := make([]map[string]any, 0, len(m.RatingChanges))
	for _, c := range m.RatingChanges {
		changes = append(changes, map[string]any{
			"player_id":     c.PlayerID.String(),
			"rating_before": c.RatingBefore,
			"rating_after":  c.RatingAfter,
		})
	}
	out := map[string]any{
		"id":             m.ID.String(),
		"game_mode":      m.GameMode,
		"region":         m.Region,
		"status":         m.Status,
		"quality_score":  m.QualityScore,
		"rating_spread":  m.RatingSpread,
		"team_delta":     m.TeamDelta,
		"avg_latency_ms": m.AvgLatencyMs,
		"latency_spread": m.LatencySpread,
		"created_at":     m.CreatedAt.UTC().Format(time.RFC3339Nano),
		"teams": []map[string]any{
			{"team": 1, "avg_rating": avg(1), "players": teams[1]},
			{"team": 2, "avg_rating": avg(2), "players": teams[2]},
		},
	}
	if m.ServerID != "" {
		out["server"] = map[string]any{
			"id":    m.ServerID,
			"host":  m.ServerHost,
			"port":  m.ServerPort,
			"token": m.ConnectionToken,
		}
		out["server_id"] = m.ServerID
		out["server_host"] = m.ServerHost
		out["server_port"] = m.ServerPort
		out["connection_token"] = m.ConnectionToken
	}
	if m.AcceptDeadlineAt != nil {
		out["accept_deadline_at"] = m.AcceptDeadlineAt.UTC().Format(time.RFC3339Nano)
	}
	if m.StartedAt != nil {
		out["started_at"] = m.StartedAt.UTC().Format(time.RFC3339Nano)
	}
	if m.CompletedAt != nil {
		out["completed_at"] = m.CompletedAt.UTC().Format(time.RFC3339Nano)
	}
	if m.WinnerTeam != 0 {
		out["winner_team"] = m.WinnerTeam
	}
	if len(changes) > 0 {
		out["rating_changes"] = changes
	}
	return out
}

func partyJSON(p party.Party) map[string]any {
	members := make([]map[string]any, 0, len(p.Members))
	for _, m := range p.Members {
		members = append(members, map[string]any{
			"player_id":  m.PlayerID.String(),
			"username":   m.Username,
			"rating":     m.Rating,
			"latency_ms": m.LatencyMs,
			"leader":     m.PlayerID == p.LeaderID,
		})
	}
	return map[string]any{
		"id":         p.ID.String(),
		"leader_id":  p.LeaderID.String(),
		"status":     p.Status,
		"created_at": p.CreatedAt.UTC().Format(time.RFC3339Nano),
		"members":    members,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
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
