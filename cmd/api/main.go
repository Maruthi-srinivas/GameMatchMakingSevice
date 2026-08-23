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
	httpapi "bematchservice/internal/http"
	"bematchservice/internal/matchmaking"
	"bematchservice/internal/notification"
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

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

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
	go hub.Run()
	go bus.Subscribe(ctx, hub)

	svc := matchmaking.NewService(
		repository.NewPlayerRepo(pool),
		repository.NewMatchRepo(pool),
		repository.NewPartyRepo(pool),
		q,
		bus,
	)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.New(svc, hub, bus, q, log),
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
