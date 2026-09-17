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
	"bematchservice/internal/obs"
	"bematchservice/internal/repository"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("allocator exited", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	addr := cfg.HTTPAddr
	if addr == "" || addr == ":8080" {
		addr = ":8081"
	}
	service := cfg.OTELService
	if service == "" {
		service = "allocator"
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

	ready := obs.Pingers{DB: pool}
	obs.RunCollector(ctx, 5*time.Second, func(c context.Context) {
		obs.SamplePings(c, ready)
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           gameserver.NewHandler(repository.NewGameServerRepo(pool), cfg.AllocFailRate, pool, log),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("allocator listening", "addr", addr, "fail_rate", cfg.AllocFailRate)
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
