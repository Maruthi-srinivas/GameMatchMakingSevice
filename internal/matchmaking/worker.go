package matchmaking

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"bematchservice/internal/config"
	"bematchservice/internal/match"
	"bematchservice/internal/obs"
	"bematchservice/internal/party"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

type Worker struct {
	queue      *queue.Store
	matches    *repository.MatchRepo
	parties    *repository.PartyRepo
	life       *Lifecycle
	queues     []config.QueueRef
	window     int
	tick       time.Duration
	mmr        MMRConfig
	workerID   string
	claimLease time.Duration
	log        *slog.Logger
}

func NewWorker(q *queue.Store, matches *repository.MatchRepo, parties *repository.PartyRepo, life *Lifecycle, cfg config.Config, log *slog.Logger) *Worker {
	window := cfg.CandidateWindow
	if window < MatchSize {
		window = MatchSize
	}
	every := cfg.MMRExpandEvery.Milliseconds()
	if every <= 0 {
		every = 5000
	}
	latencyEvery := cfg.LatencyExpandEvery.Milliseconds()
	if latencyEvery <= 0 {
		latencyEvery = 5000
	}
	w := &Worker{
		queue:   q,
		matches: matches,
		parties: parties,
		life:    life,
		queues:  cfg.Queues,
		window:  window,
		tick:    cfg.WorkerTick,
		mmr: MMRConfig{
			BaseRange:            cfg.MMRBaseRange,
			ExpandEveryMs:        every,
			ExpandBy:             cfg.MMRExpandBy,
			MaxRange:             cfg.MMRMaxRange,
			LatencyBase:          cfg.LatencyBaseRange,
			LatencyExpandEveryMs: latencyEvery,
			LatencyExpandBy:      cfg.LatencyExpandBy,
			LatencyMax:           cfg.LatencyMaxRange,
			LatencyWeight:        cfg.LatencyWeight,
		},
		workerID:   cfg.WorkerID,
		claimLease: cfg.ClaimLease,
		log:        log,
	}
	if w.workerID == "" {
		w.workerID = "worker"
	}
	if w.claimLease <= 0 {
		w.claimLease = 5 * time.Second
	}
	return w
}

func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.tick)
	defer ticker.Stop()

	w.log.Info("worker started", "id", w.workerID, "tick", w.tick, "lease", w.claimLease, "queues", len(w.queues))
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
	start := time.Now()
	defer func() {
		obs.WorkerTick.Observe(time.Since(start).Seconds())
	}()
	if _, err := w.queue.SweepExpired(ctx, time.Now()); err != nil {
		return err
	}
	if w.life != nil {
		if err := w.life.Tick(ctx); err != nil {
			w.log.Error("lifecycle tick failed", "err", err)
		}
	}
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

	units := GroupUnits(cands)
	var assignments []Assignment
	var selected []queue.Candidate

	if HasParty(units) {
		packed := SelectUnits(units, MatchSize, w.mmr)
		if FlattenCount(packed) < MatchSize {
			return nil
		}
		assignments = AssignPartyTeams(packed)
		selected = FlattenUnits(packed)
	} else {
		selected = SelectPlayers(cands, MatchSize, w.mmr)
		if len(selected) < MatchSize {
			return nil
		}
		assignments = SnakeTeams(selected)
	}

	quality := ComputeQuality(assignments)
	matchID := uuid.New()
	token := uuid.NewString()
	ids := make([]uuid.UUID, 0, len(assignments))
	for _, a := range assignments {
		ids = append(ids, a.PlayerID)
	}

	ctx, span := obs.Tracer().Start(ctx, "matchmaking.processQueue")
	defer span.End()

	claimCtx, claimSpan := obs.Tracer().Start(ctx, "matchmaking.claim")
	err = w.queue.Claim(claimCtx, matchID, mode, region, ids, token, w.workerID, w.claimLease)
	claimSpan.End()
	if err != nil {
		if errors.Is(err, queue.ErrClaimFailed) {
			obs.ClaimFailures.Inc()
			w.log.Info("claim lost, will retry", "mode", mode, "region", region, "worker", w.workerID)
			return nil
		}
		return err
	}

	stopRenew := w.renewWhile(ctx, matchID, token)
	defer stopRenew()

	m := match.Match{
		ID:            matchID,
		GameMode:      mode,
		Region:        region,
		Status:        match.StatusMatched,
		QualityScore:  quality.Score,
		RatingSpread:  quality.RatingSpread,
		TeamDelta:     quality.TeamDelta,
		AvgLatencyMs:  quality.AvgLatency,
		LatencySpread: quality.LatencySpread,
	}
	players := make([]repository.NewMatchPlayer, 0, len(assignments))
	for _, a := range assignments {
		players = append(players, repository.NewMatchPlayer{
			PlayerID:      a.PlayerID,
			Team:          a.Team,
			RatingAtMatch: a.Rating,
		})
	}

	persistCtx, persistSpan := obs.Tracer().Start(ctx, "matchmaking.persist")
	err = w.matches.Create(persistCtx, m, players, outboxEvent(matchFoundEvent(match.Match{
		ID:            matchID,
		GameMode:      mode,
		Region:        region,
		QualityScore:  quality.Score,
		AvgLatencyMs:  quality.AvgLatency,
		LatencySpread: quality.LatencySpread,
		Players:       matchPlayersFromAssignments(assignments),
	})))
	persistSpan.End()
	if err != nil {
		w.log.Error("persist match failed, releasing claim", "match_id", matchID, "err", err)
		if relErr := w.queue.Release(ctx, matchID, token); relErr != nil {
			return errors.Join(err, relErr)
		}
		return err
	}

	commitCtx, commitSpan := obs.Tracer().Start(ctx, "matchmaking.commit")
	err = w.queue.Commit(commitCtx, matchID, token)
	commitSpan.End()
	if err != nil {
		w.log.Error("commit claim failed", "match_id", matchID, "err", err)
		return err
	}

	obs.MatchesCreated.WithLabelValues(region).Inc()
	nowMs := time.Now().UnixMilli()
	for _, c := range selected {
		if c.JoinedAtMs > 0 && nowMs >= c.JoinedAtMs {
			obs.WaitSeconds.Observe(float64(nowMs-c.JoinedAtMs) / 1000)
		}
	}

	w.markPartiesMatched(ctx, assignments)

	if w.life != nil {
		if err := w.life.Allocate(ctx, matchID); err != nil {
			w.log.Error("allocate after commit", "match_id", matchID, "err", err)
		}
	}

	w.log.Info("match created",
		"match_id", matchID,
		"mode", mode,
		"region", region,
		"players", len(ids),
		"quality", quality.Score,
		"avg_latency_ms", quality.AvgLatency,
		"latency_spread", quality.LatencySpread,
		"worker", w.workerID,
	)
	return nil
}

func (w *Worker) renewWhile(ctx context.Context, matchID uuid.UUID, token string) func() {
	lease := w.claimLease
	if lease <= 0 {
		lease = 5 * time.Second
	}
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(lease / 2)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				if err := w.queue.Renew(ctx, matchID, token, lease); err != nil {
					w.log.Warn("renew claim failed", "match_id", matchID, "err", err)
				}
			}
		}
	}()
	return func() { close(done) }
}

func FlattenCount(units []Unit) int {
	n := 0
	for _, u := range units {
		n += u.Size
	}
	return n
}

func (w *Worker) markPartiesMatched(ctx context.Context, assignments []Assignment) {
	seen := map[uuid.UUID]struct{}{}
	var ids []uuid.UUID
	for _, a := range assignments {
		if a.PartyID == uuid.Nil {
			continue
		}
		if _, ok := seen[a.PartyID]; ok {
			continue
		}
		seen[a.PartyID] = struct{}{}
		ids = append(ids, a.PartyID)
	}
	if len(ids) == 0 || w.parties == nil {
		return
	}
	for _, id := range ids {
		if err := w.parties.SetStatus(ctx, id, party.StatusMatched); err != nil {
			w.log.Error("mark party matched", "party_id", id, "err", err)
		}
	}
}

func matchPlayersFromAssignments(assignments []Assignment) []match.Player {
	out := make([]match.Player, 0, len(assignments))
	for _, a := range assignments {
		out = append(out, match.Player{
			PlayerID:      a.PlayerID,
			Team:          a.Team,
			RatingAtMatch: a.Rating,
		})
	}
	return out
}
