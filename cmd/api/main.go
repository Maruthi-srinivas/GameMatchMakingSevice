package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bematchservice/internal/config"
	"bematchservice/internal/gameserver"
	httpapi "bematchservice/internal/http"
	"bematchservice/internal/matchmaking"
	"bematchservice/internal/notification"
	"bematchservice/internal/obs"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("api exited", "err", err)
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
		service = "api"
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

	hub := notification.NewHub(log)
	bus := notification.NewBus(rdb, log)
	matches := repository.NewMatchRepo(pool)
	go hub.Run()
	go bus.Subscribe(ctx, hub)
	go bus.RelayOutbox(ctx, matches)

	ready := obs.Pingers{Redis: q, DB: pool}
	refs := make([]obs.QueueRef, 0, len(cfg.Queues))
	for _, qr := range cfg.Queues {
		refs = append(refs, obs.QueueRef{Mode: qr.Mode, Region: qr.Region})
	}
	obs.RunCollector(ctx, 5*time.Second, func(c context.Context) {
		obs.SamplePings(c, ready)
		obs.SampleQueues(c, q, refs)
		obs.WSConnections.Set(float64(hub.Count()))
	})

	life := matchmaking.NewLifecycle(
		q,
		matches,
		repository.NewPartyRepo(pool),
		gameserver.NewClient(cfg.AllocatorURL),
		cfg.AcceptTimeout,
		cfg.MatchDuration,
		cfg.RatingWinDelta,
		log,
	)
	svc := matchmaking.NewService(
		repository.NewPlayerRepo(pool),
		matches,
		repository.NewPartyRepo(pool),
		q,
		bus,
		life,
	)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.New(svc, hub, bus, q, ready, log),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.HTTPAddr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}
