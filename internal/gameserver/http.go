package gameserver

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"bematchservice/internal/obs"
	"bematchservice/internal/repository"
)

type Handler struct {
	servers *repository.GameServerRepo
	fail    float64
	log     *slog.Logger
}

func NewHandler(servers *repository.GameServerRepo, failRate float64, db obs.Pinger, log *slog.Logger) http.Handler {
	if failRate < 0 {
		failRate = 0
	}
	if failRate > 1 {
		failRate = 1
	}
	h := &Handler{servers: servers, fail: failRate, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /readyz", obs.ReadyHandler(obs.Pingers{DB: db}))
	mux.Handle("GET /metrics", obs.MetricsHandler())
	mux.HandleFunc("POST /allocate", h.allocate)
	mux.HandleFunc("POST /release", h.release)
	return obs.WrapHTTP("allocator", log, mux)
}

func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) allocate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MatchID string `json:"match_id"`
		Region  string `json:"region"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	matchID, err := uuid.Parse(strings.TrimSpace(body.MatchID))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "match_id must be a UUID"})
		return
	}
	if h.fail > 0 && rand.Float64() < h.fail {
		h.log.Info("forced allocate failure", "match_id", matchID)
		obs.AllocatorRequests.WithLabelValues("forced_fail").Inc()
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "allocation failed"})
		return
	}
	srv, err := h.servers.Allocate(r.Context(), matchID, strings.TrimSpace(body.Region))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			obs.AllocatorRequests.WithLabelValues("none_available").Inc()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "no servers available"})
			return
		}
		obs.AllocatorRequests.WithLabelValues("error").Inc()
		h.log.Error("allocate", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	obs.AllocatorRequests.WithLabelValues("ok").Inc()
	writeJSON(w, http.StatusOK, map[string]any{
		"server_id": srv.ID,
		"host":      srv.Host,
		"port":      srv.Port,
		"token":     uuid.NewString(),
		"status":    srv.Status,
	})
}

func (h *Handler) release(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ServerID string `json:"server_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if err := h.servers.Release(r.Context(), strings.TrimSpace(body.ServerID)); err != nil {
		h.log.Error("release", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
