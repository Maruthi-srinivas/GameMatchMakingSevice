package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bematchservice/internal/config"
	"bematchservice/internal/gameserver"
	"bematchservice/internal/matchmaking"
	"bematchservice/internal/obs"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("worker exited", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	service := cfg.OTELService
	if service == "" {
		service = "worker"
	}
	metricsAddr := cfg.MetricsAddr
	if metricsAddr == "" {
		metricsAddr = ":9090"
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTracer, err := obs.InitTracer(ctx, service, cfg.OTELEndpoint)
	if err != nil {
		log.Error("tracer init failed, continuing without traces", "err", err)
		shutdownTracer = func(context.Context) error { return nil }
	}
	defer func() { _ = shutdownTracer(context.Background()) }()

	pool, err := repository.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	rdb := queue.NewClient(cfg.RedisAddr)
	defer rdb.Close()

	q := queue.New(rdb, cfg.QueueTTL)
	if err := q.Ping(ctx); err != nil {
		return err
	}

	ready := obs.Pingers{Redis: q, DB: pool}
	admin := obs.ListenAdmin(metricsAddr, ready, log)
	if admin != nil {
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = admin.Shutdown(shutdownCtx)
		}()
	}

	refs := make([]obs.QueueRef, 0, len(cfg.Queues))
	for _, qr := range cfg.Queues {
		refs = append(refs, obs.QueueRef{Mode: qr.Mode, Region: qr.Region})
	}
	obs.RunCollector(ctx, 5*time.Second, func(c context.Context) {
		obs.SamplePings(c, ready)
		obs.SampleQueues(c, q, refs)
	})

	matches := repository.NewMatchRepo(pool)
	parties := repository.NewPartyRepo(pool)
	life := matchmaking.NewLifecycle(
		q,
		matches,
		parties,
		gameserver.NewClient(cfg.AllocatorURL),
		cfg.AcceptTimeout,
		cfg.MatchDuration,
		cfg.RatingWinDelta,
		log,
	)
	worker := matchmaking.NewWorker(q, matches, parties, life, cfg, log)
	return worker.Run(ctx)
}
