package matchmaking

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"bematchservice/internal/config"
	"bematchservice/internal/match"
	"bematchservice/internal/notification"
	"bematchservice/internal/party"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

type Worker struct {
	queue      *queue.Store
	matches    *repository.MatchRepo
	parties    *repository.PartyRepo
	bus        EventPublisher
	queues     []config.QueueRef
	window     int
	tick       time.Duration
	mmr        MMRConfig
	workerID   string
	claimLease time.Duration
	log        *slog.Logger
}

func NewWorker(q *queue.Store, matches *repository.MatchRepo, parties *repository.PartyRepo, bus EventPublisher, cfg config.Config, log *slog.Logger) *Worker {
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
		bus:     bus,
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
	if _, err := w.queue.SweepExpired(ctx, time.Now()); err != nil {
		return err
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

	if err := w.queue.Claim(ctx, matchID, mode, region, ids, token, w.workerID, w.claimLease); err != nil {
		if errors.Is(err, queue.ErrClaimFailed) {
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

	if err := w.matches.Create(ctx, m, players); err != nil {
		w.log.Error("persist match failed, releasing claim", "match_id", matchID, "err", err)
		if relErr := w.queue.Release(ctx, matchID, token); relErr != nil {
			return errors.Join(err, relErr)
		}
		return err
	}

	if err := w.queue.Commit(ctx, matchID, token); err != nil {
		w.log.Error("commit claim failed", "match_id", matchID, "err", err)
		return err
	}

	w.markPartiesMatched(ctx, assignments)

	persisted, err := w.matches.Get(ctx, matchID)
	if err != nil {
		w.log.Error("load match for event failed", "match_id", matchID, "err", err)
	} else {
		w.publishMatchFound(ctx, persisted)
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

func (w *Worker) publishMatchFound(ctx context.Context, m match.Match) {
	if w.bus == nil {
		return
	}
	teams := map[int][]notification.TeamPlayer{
		1: {},
		2: {},
	}
	ids := make([]string, 0, len(m.Players))
	for _, p := range m.Players {
		ids = append(ids, p.PlayerID.String())
		teams[p.Team] = append(teams[p.Team], notification.TeamPlayer{
			PlayerID:      p.PlayerID.String(),
			Username:      p.Username,
			RatingAtMatch: p.RatingAtMatch,
		})
	}
	_ = w.bus.Publish(ctx, notification.Event{
		Type:          notification.TypeMatchFound,
		MatchID:       m.ID.String(),
		GameMode:      m.GameMode,
		Region:        m.Region,
		PlayerIDs:     ids,
		AvgLatencyMs:  m.AvgLatencyMs,
		LatencySpread: m.LatencySpread,
		QualityScore:  m.QualityScore,
		Teams: []notification.Team{
			{Team: 1, Players: teams[1]},
			{Team: 2, Players: teams[2]},
		},
	})
}
