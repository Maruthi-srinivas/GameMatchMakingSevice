package obs

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type Pinger interface {
	Ping(ctx context.Context) error
}

type Pingers struct {
	Redis Pinger
	DB    Pinger
}

func SkipPath(path string) bool {
	switch strings.TrimSpace(path) {
	case "/healthz", "/readyz", "/metrics":
		return true
	default:
		return false
	}
}

func ReadyHandler(deps Pingers) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		type result struct {
			Name string `json:"name"`
			OK   bool   `json:"ok"`
			Err  string `json:"error,omitempty"`
		}
		checks := make([]result, 0, 2)
		ok := true

		if deps.Redis != nil {
			start := time.Now()
			err := deps.Redis.Ping(ctx)
			RedisPing.Observe(time.Since(start).Seconds())
			item := result{Name: "redis", OK: err == nil}
			if err != nil {
				ok = false
				item.Err = err.Error()
				Ready.WithLabelValues("redis").Set(0)
			} else {
				Ready.WithLabelValues("redis").Set(1)
			}
			checks = append(checks, item)
		}
		if deps.DB != nil {
			start := time.Now()
			err := deps.DB.Ping(ctx)
			DBPing.Observe(time.Since(start).Seconds())
			item := result{Name: "postgres", OK: err == nil}
			if err != nil {
				ok = false
				item.Err = err.Error()
				Ready.WithLabelValues("postgres").Set(0)
			} else {
				Ready.WithLabelValues("postgres").Set(1)
			}
			checks = append(checks, item)
		}

		status := http.StatusOK
		body := map[string]any{"status": "ok", "checks": checks}
		if !ok {
			status = http.StatusServiceUnavailable
			body["status"] = "unavailable"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
}

func SamplePings(ctx context.Context, deps Pingers) {
	if deps.Redis != nil {
		start := time.Now()
		err := deps.Redis.Ping(ctx)
		RedisPing.Observe(time.Since(start).Seconds())
		if err != nil {
			Ready.WithLabelValues("redis").Set(0)
		} else {
			Ready.WithLabelValues("redis").Set(1)
		}
	}
	if deps.DB != nil {
		start := time.Now()
		err := deps.DB.Ping(ctx)
		DBPing.Observe(time.Since(start).Seconds())
		if err != nil {
			Ready.WithLabelValues("postgres").Set(0)
		} else {
			Ready.WithLabelValues("postgres").Set(1)
		}
	}
}
