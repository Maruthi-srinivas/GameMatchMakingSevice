package matchmaking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"bematchservice/internal/gameserver"
	"bematchservice/internal/match"
	"bematchservice/internal/obs"
	"bematchservice/internal/party"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

type Lifecycle struct {
	queue     *queue.Store
	matches   *repository.MatchRepo
	parties   *repository.PartyRepo
	alloc     *gameserver.Client
	acceptFor time.Duration
	playFor   time.Duration
	delta     int
	log       *slog.Logger
}

func NewLifecycle(q *queue.Store, matches *repository.MatchRepo, parties *repository.PartyRepo, alloc *gameserver.Client, acceptFor, playFor time.Duration, delta int, log *slog.Logger) *Lifecycle {
	if acceptFor <= 0 {
		acceptFor = 15 * time.Second
	}
	if playFor <= 0 {
		playFor = 8 * time.Second
	}
	if delta <= 0 {
		delta = 25
	}
	return &Lifecycle{
		queue:     q,
		matches:   matches,
		parties:   parties,
		alloc:     alloc,
		acceptFor: acceptFor,
		playFor:   playFor,
		delta:     delta,
		log:       log,
	}
}

func (l *Lifecycle) Allocate(ctx context.Context, matchID uuid.UUID) error {
	ctx, span := obs.Tracer().Start(ctx, "matchmaking.allocate")
	defer span.End()
	if l == nil || l.matches == nil {
		return nil
	}
	if err := l.matches.SetStatus(ctx, matchID, match.StatusServerAllocating); err != nil {
		return err
	}
	m, err := l.matches.Get(ctx, matchID)
	if err != nil {
		return err
	}
	if l.alloc == nil {
		return fmt.Errorf("allocator is not configured")
	}
	asg, err := l.alloc.Allocate(ctx, matchID, m.Region)
	if err != nil {
		obs.AllocFailures.Inc()
		l.log.Error("allocate failed, cancelling", "match_id", matchID, "err", err)
		_, cerr := l.CancelMatch(ctx, m, true)
		return errors.Join(err, cerr)
	}
	deadline := time.Now().Add(l.acceptFor)
	m.ServerID = asg.ServerID
	m.ServerHost = asg.Host
	m.ServerPort = asg.Port
	m.ConnectionToken = asg.Token
	ready := serverReadyEvent(m)
	if err := l.matches.SetAssignment(ctx, matchID, asg, deadline, outboxEvent(ready)); err != nil {
		_ = l.alloc.Release(ctx, asg.ServerID)
		return err
	}
	l.log.Info("server ready", "match_id", matchID, "server_id", asg.ServerID)
	return nil
}

func (l *Lifecycle) Tick(ctx context.Context) error {
	if l == nil || l.matches == nil {
		return nil
	}
	now := time.Now()
	expired, err := l.matches.ListReadyExpired(ctx, now)
	if err != nil {
		return err
	}
	for _, m := range expired {
		if allAccepted(m) {
			continue
		}
		if _, err := l.CancelMatch(ctx, m, true); err != nil {
			l.log.Error("accept timeout cancel failed", "match_id", m.ID, "err", err)
		} else {
			l.log.Info("accept timeout, requeued", "match_id", m.ID)
		}
	}
	if _, err := l.matches.StartDue(ctx, now); err != nil {
		return err
	}
	due, err := l.matches.ListInGameExpired(ctx, now.Add(-l.playFor))
	if err != nil {
		return err
	}
	for _, m := range due {
		if _, err := l.CompleteMatch(ctx, m, pickWinner(m)); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				continue
			}
			l.log.Error("auto complete failed", "match_id", m.ID, "err", err)
		}
	}
	return nil
}

func (l *Lifecycle) Accept(ctx context.Context, matchID, playerID uuid.UUID) (match.Match, error) {
	m, err := l.matches.Accept(ctx, matchID, playerID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return match.Match{}, ErrPlayerNotFound
		}
		if errors.Is(err, repository.ErrConflict) {
			return match.Match{}, ErrConflict
		}
		return match.Match{}, err
	}
	return m, nil
}

func (l *Lifecycle) CancelByPlayer(ctx context.Context, matchID, playerID uuid.UUID) (match.Match, error) {
	m, err := l.matches.Get(ctx, matchID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return match.Match{}, ErrPlayerNotFound
		}
		return match.Match{}, err
	}
	found := false
	for _, p := range m.Players {
		if p.PlayerID == playerID {
			found = true
			break
		}
	}
	if !found {
		return match.Match{}, ErrPlayerNotFound
	}
	if m.Status != match.StatusReady && m.Status != match.StatusMatched && m.Status != match.StatusServerAllocating {
		return match.Match{}, ErrConflict
	}
	return l.CancelMatch(ctx, m, true)
}

func (l *Lifecycle) CompleteByRequest(ctx context.Context, matchID uuid.UUID, winnerTeam int) (match.Match, error) {
	m, err := l.matches.Get(ctx, matchID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return match.Match{}, ErrPlayerNotFound
		}
		return match.Match{}, err
	}
	if winnerTeam == 0 {
		winnerTeam = pickWinner(m)
	}
	return l.CompleteMatch(ctx, m, winnerTeam)
}

func (l *Lifecycle) CancelMatch(ctx context.Context, m match.Match, requeue bool) (match.Match, error) {
	if m.Status == match.StatusCancelled || m.Status == match.StatusCompleted {
		return m, nil
	}
	cancelled, err := l.matches.Cancel(ctx, m.ID, outboxEvent(cancelledEvent(m)), outboxEvent(requeuedEvent(m)))
	if err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return m, nil
		}
		return match.Match{}, err
	}
	if cancelled.ServerID != "" && l.alloc != nil {
		if relErr := l.alloc.Release(ctx, cancelled.ServerID); relErr != nil {
			l.log.Error("release server after cancel", "server_id", cancelled.ServerID, "err", relErr)
		}
	}
	ids := playerUUIDsFromMatch(cancelled)
	if requeue {
		if err := l.requeuePlayers(ctx, cancelled); err != nil {
			return cancelled, err
		}
		if l.parties != nil {
			_ = l.parties.SetMatchedLeaders(ctx, ids, party.StatusQueued)
		}
	} else if l.queue != nil {
		_ = l.queue.ClearPlayers(ctx, ids)
		if l.parties != nil {
			_ = l.parties.SetMatchedLeaders(ctx, ids, party.StatusOpen)
		}
	}
	return cancelled, nil
}

func (l *Lifecycle) CompleteMatch(ctx context.Context, m match.Match, winnerTeam int) (match.Match, error) {
	m.WinnerTeam = winnerTeam
	done, err := l.matches.Complete(ctx, m.ID, winnerTeam, l.delta, outboxEvent(completedEvent(m)))
	if err != nil {
		return match.Match{}, err
	}
	ids := playerUUIDsFromMatch(done)
	if l.queue != nil {
		if err := l.queue.ClearPlayers(ctx, ids); err != nil {
			l.log.Error("clear redis after complete", "err", err)
		}
	}
	if done.ServerID != "" && l.alloc != nil {
		if relErr := l.alloc.Release(ctx, done.ServerID); relErr != nil {
			l.log.Error("release server after complete", "server_id", done.ServerID, "err", relErr)
		}
	}
	if l.parties != nil {
		_ = l.parties.SetMatchedLeaders(ctx, ids, party.StatusOpen)
	}
	l.log.Info("match completed", "match_id", done.ID, "winner_team", done.WinnerTeam)
	return done, nil
}

func (l *Lifecycle) requeuePlayers(ctx context.Context, m match.Match) error {
	if l.queue == nil {
		return nil
	}
	now := time.Now().UnixMilli()
	cands := make([]queue.Candidate, 0, len(m.Players))
	for _, p := range m.Players {
		st, err := l.queue.Status(ctx, p.PlayerID)
		if err != nil {
			continue
		}
		if st.Status != queue.StatusMatched && st.Status != queue.StatusClaimed {
			continue
		}
		cands = append(cands, queue.Candidate{
			PlayerID:   p.PlayerID,
			Rating:     p.RatingAtMatch,
			LatencyMs:  0,
			JoinedAtMs: now,
			Mode:       m.GameMode,
			Region:     m.Region,
			PartyID:    st.PartyID,
		})
	}
	return l.queue.Requeue(ctx, cands)
}

func allAccepted(m match.Match) bool {
	if len(m.Players) == 0 {
		return false
	}
	for _, p := range m.Players {
		if !p.Accepted {
			return false
		}
	}
	return true
}
