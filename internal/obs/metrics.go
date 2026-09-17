package obs

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	HTTPRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request duration.",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
	}, []string{"method", "route", "status"})

	QueueDepth = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "matchmaking_queue_depth",
		Help: "Players currently queued by region.",
	}, []string{"mode", "region"})

	WSConnections = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "matchmaking_websocket_connections",
		Help: "Open matchmaking WebSocket connections on this API replica.",
	})

	DBPing = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "db_ping_seconds",
		Help:    "PostgreSQL ping latency.",
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1},
	})

	RedisPing = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "redis_ping_seconds",
		Help:    "Redis ping latency.",
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1},
	})

	Ready = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "matchmaking_ready",
		Help: "1 if a dependency last pinged successfully, else 0.",
	}, []string{"dep"})

	MatchesCreated = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "matchmaking_matches_created_total",
		Help: "Matches persisted after a successful claim.",
	}, []string{"region"})

	ClaimFailures = promauto.NewCounter(prometheus.CounterOpts{
		Name: "matchmaking_claim_failures_total",
		Help: "Lua claim lost to another worker.",
	})

	ClaimedLeases = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "matchmaking_claimed_leases",
		Help: "Active CLAIMED leases in Redis (ZCARD claims:expiring).",
	})

	AllocFailures = promauto.NewCounter(prometheus.CounterOpts{
		Name: "matchmaking_allocation_failures_total",
		Help: "Game-server allocations that failed after MATCH_FOUND.",
	})

	WaitSeconds = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "matchmaking_wait_seconds",
		Help:    "Time a player waited in queue before being claimed into a match.",
		Buckets: []float64{1, 2, 5, 10, 20, 30, 60, 120, 300},
	})

	WorkerTick = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "matchmaking_worker_tick_seconds",
		Help:    "Duration of one worker tick.",
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5},
	})

	AllocatorRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "allocator_requests_total",
		Help: "Allocator HTTP allocate attempts.",
	}, []string{"result"})
)

func MetricsHandler() http.Handler {
	return promhttp.Handler()
}

func ObserveHTTP(method, route string, status int, seconds float64) {
	if route == "" {
		route = "unknown"
	}
	HTTPRequestDuration.WithLabelValues(method, route, itoa(status)).Observe(seconds)
}

func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
