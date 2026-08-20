package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"bematchservice/internal/config"
	"bematchservice/internal/matchmaking"
	"bematchservice/internal/notification"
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

	worker := matchmaking.NewWorker(
		q,
		repository.NewMatchRepo(pool),
		repository.NewPartyRepo(pool),
		notification.NewBus(rdb, log),
		cfg,
		log,
	)
	return worker.Run(ctx)
}
