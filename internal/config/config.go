package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL        string
	RedisAddr          string
	HTTPAddr           string
	WorkerTick         time.Duration
	QueueTTL           time.Duration
	CandidateWindow    int
	Queues             []QueueRef
	MMRBaseRange       int
	MMRExpandEvery     time.Duration
	MMRExpandBy        int
	MMRMaxRange        int
	LatencyBaseRange   int
	LatencyExpandEvery time.Duration
	LatencyExpandBy    int
	LatencyMaxRange    int
	LatencyWeight      int
	WorkerID           string
	ClaimLease         time.Duration
	AllocatorURL       string
	AllocFailRate      float64
	AcceptTimeout      time.Duration
	MatchDuration      time.Duration
	RatingWinDelta     int
	MetricsAddr        string
	OTELEndpoint       string
	OTELService        string
}

type QueueRef struct {
	Mode   string
	Region string
}

func Load() (Config, error) {
	tickMS, err := envInt("WORKER_TICK_MS", 500)
	if err != nil {
		return Config{}, err
	}
	ttlSec, err := envInt("QUEUE_TTL_SECONDS", 1800)
	if err != nil {
		return Config{}, err
	}
	window, err := envInt("CANDIDATE_WINDOW", 30)
	if err != nil {
		return Config{}, err
	}
	mmrBase, err := envInt("MMR_BASE_RANGE", 300)
	if err != nil {
		return Config{}, err
	}
	mmrEvery, err := envInt("MMR_EXPAND_EVERY_MS", 5000)
	if err != nil {
		return Config{}, err
	}
	mmrBy, err := envInt("MMR_EXPAND_BY", 50)
	if err != nil {
		return Config{}, err
	}
	mmrMax, err := envInt("MMR_MAX_RANGE", 2000)
	if err != nil {
		return Config{}, err
	}
	latBase, err := envInt("LATENCY_BASE_RANGE", 50)
	if err != nil {
		return Config{}, err
	}
	latEvery, err := envInt("LATENCY_EXPAND_EVERY_MS", 5000)
	if err != nil {
		return Config{}, err
	}
	latBy, err := envInt("LATENCY_EXPAND_BY", 50)
	if err != nil {
		return Config{}, err
	}
	latMax, err := envInt("LATENCY_MAX_RANGE", 400)
	if err != nil {
		return Config{}, err
	}
	latWeight, err := envInt("LATENCY_WEIGHT", 2)
	if err != nil {
		return Config{}, err
	}
	claimMS, err := envInt("CLAIM_LEASE_MS", 5000)
	if err != nil {
		return Config{}, err
	}
	acceptMS, err := envInt("ACCEPT_TIMEOUT_MS", 15000)
	if err != nil {
		return Config{}, err
	}
	matchMS, err := envInt("MATCH_DURATION_MS", 8000)
	if err != nil {
		return Config{}, err
	}
	delta, err := envInt("RATING_WIN_DELTA", 25)
	if err != nil {
		return Config{}, err
	}
	failRate, err := envFloat("ALLOC_FAIL_RATE", 0)
	if err != nil {
		return Config{}, err
	}

	workerID := env("WORKER_ID", "")
	if workerID == "" {
		workerID = env("HOSTNAME", "")
	}
	if workerID == "" {
		if host, err := os.Hostname(); err == nil {
			workerID = strings.TrimSpace(host)
		}
	}
	if workerID == "" {
		workerID = "worker"
	}

	cfg := Config{
		DatabaseURL:        env("DATABASE_URL", "postgres://matchmaking:matchmaking@postgres:5432/matchmaking?sslmode=disable"),
		RedisAddr:          env("REDIS_ADDR", "redis:6379"),
		HTTPAddr:           env("HTTP_ADDR", ":8080"),
		WorkerTick:         time.Duration(tickMS) * time.Millisecond,
		QueueTTL:           time.Duration(ttlSec) * time.Second,
		CandidateWindow:    window,
		Queues:             parseQueues(env("QUEUES", "ranked_5v5:na,ranked_5v5:eu")),
		MMRBaseRange:       mmrBase,
		MMRExpandEvery:     time.Duration(mmrEvery) * time.Millisecond,
		MMRExpandBy:        mmrBy,
		MMRMaxRange:        mmrMax,
		LatencyBaseRange:   latBase,
		LatencyExpandEvery: time.Duration(latEvery) * time.Millisecond,
		LatencyExpandBy:    latBy,
		LatencyMaxRange:    latMax,
		LatencyWeight:      latWeight,
		WorkerID:           workerID,
		ClaimLease:         time.Duration(claimMS) * time.Millisecond,
		AllocatorURL:       env("ALLOCATOR_URL", "http://allocator:8081"),
		AllocFailRate:      failRate,
		AcceptTimeout:      time.Duration(acceptMS) * time.Millisecond,
		MatchDuration:      time.Duration(matchMS) * time.Millisecond,
		RatingWinDelta:     delta,
		MetricsAddr:        env("METRICS_ADDR", ""),
		OTELEndpoint:       env("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		OTELService:        env("OTEL_SERVICE_NAME", ""),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.RedisAddr == "" {
		return Config{}, fmt.Errorf("REDIS_ADDR is required")
	}
	if len(cfg.Queues) == 0 {
		return Config{}, fmt.Errorf("QUEUES must contain at least one mode:region pair")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return n, nil
}

func envFloat(key string, fallback float64) (float64, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return n, nil
}

func parseQueues(raw string) []QueueRef {
	parts := strings.Split(raw, ",")
	out := make([]QueueRef, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		mode, region, ok := strings.Cut(part, ":")
		if !ok || mode == "" || region == "" {
			continue
		}
		out = append(out, QueueRef{Mode: mode, Region: region})
	}
	return out
}
