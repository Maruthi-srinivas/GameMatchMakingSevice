package matchmaking

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"bematchservice/internal/config"
	"bematchservice/internal/match"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

type Worker struct {
	queue   *queue.Store
	matches *repository.MatchRepo
	queues  []config.QueueRef
	window  int
	tick    time.Duration
	log     *slog.Logger
}

func NewWorker(q *queue.Store, matches *repository.MatchRepo, cfg config.Config, log *slog.Logger) *Worker {
	window := cfg.CandidateWindow
	if window < MatchSize {
		window = MatchSize
	}
	return &Worker{
		queue:   q,
		matches: matches,
		queues:  cfg.Queues,
		window:  window,
		tick:    cfg.WorkerTick,
		log:     log,
	}
}

func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.tick)
	defer ticker.Stop()

	w.log.Info("worker started", "tick", w.tick, "queues", len(w.queues))
	for {
		if err := w.tickOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
			w.log.Error("worker tick failed", "err", err)
		}
		select {
		case <-ctx.Done():
			w.log.Info("worker stopping")
			return nil
		case <-ticker.C:
		}
	}
}

func (w *Worker) tickOnce(ctx context.Context) error {
	for _, q := range w.queues {
		if err := w.processQueue(ctx, q.Mode, q.Region); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) processQueue(ctx context.Context, mode, region string) error {
	size, err := w.queue.QueueSize(ctx, mode, region)
	if err != nil {
		return err
	}
	if size < MatchSize {
		return nil
	}

	cands, err := w.queue.Candidates(ctx, mode, region, w.window)
	if err != nil {
		return err
	}
	selected := SelectPlayers(cands, MatchSize)
	if len(selected) < MatchSize {
		return nil
	}

	assignments := SnakeTeams(selected)
	matchID := uuid.New()
	ids := make([]uuid.UUID, 0, len(assignments))
	for _, a := range assignments {
		ids = append(ids, a.PlayerID)
	}

	if err := w.queue.Claim(ctx, matchID, mode, region, ids); err != nil {
		if errors.Is(err, queue.ErrClaimFailed) {
			w.log.Info("claim lost, will retry", "mode", mode, "region", region)
			return nil
		}
		return err
	}

	m := match.Match{
		ID:       matchID,
		GameMode: mode,
		Region:   region,
		Status:   match.StatusMatched,
	}
	players := make([]repository.NewMatchPlayer, 0, len(assignments))
	for _, a := range assignments {
		players = append(players, repository.NewMatchPlayer{
			PlayerID:      a.PlayerID,
			Team:          a.Team,
			RatingAtMatch: a.Rating,
		})
	}

	if err := w.matches.Create(ctx, m, players); err != nil {
		w.log.Error("persist match failed, requeueing players", "match_id", matchID, "err", err)
		if rqErr := w.queue.Requeue(ctx, selected); rqErr != nil {
			return errors.Join(err, rqErr)
		}
		return err
	}

	w.log.Info("match created",
		"match_id", matchID,
		"mode", mode,
		"region", region,
		"players", len(ids),
	)
	return nil
}
