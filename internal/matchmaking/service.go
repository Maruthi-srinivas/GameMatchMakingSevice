package matchmaking

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"bematchservice/internal/match"
	"bematchservice/internal/player"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

var (
	ErrPlayerNotFound = errors.New("player not found")
	ErrConflict       = errors.New("player cannot perform this action in the current state")
)

type Service struct {
	players *repository.PlayerRepo
	matches *repository.MatchRepo
	queue   *queue.Store
}

func NewService(players *repository.PlayerRepo, matches *repository.MatchRepo, q *queue.Store) *Service {
	return &Service{players: players, matches: matches, queue: q}
}

type Status struct {
	PlayerID uuid.UUID
	Status   string
	Mode     string
	Region   string
	MatchID  uuid.UUID
}

func (s *Service) Join(ctx context.Context, playerID uuid.UUID, mode, region string) (Status, error) {
	p, err := s.players.Get(ctx, playerID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return Status{}, ErrPlayerNotFound
		}
		return Status{}, err
	}

	status, _, err := s.queue.Join(ctx, playerID, mode, region, p.Rating)
	if err != nil {
		if errors.Is(err, queue.ErrConflict) {
			return Status{}, ErrConflict
		}
		return Status{}, err
	}

	return Status{
		PlayerID: playerID,
		Status:   status,
		Mode:     mode,
		Region:   region,
	}, nil
}

func (s *Service) Leave(ctx context.Context, playerID uuid.UUID) (Status, error) {
	if _, err := s.players.Get(ctx, playerID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return Status{}, ErrPlayerNotFound
		}
		return Status{}, err
	}

	status, err := s.queue.Leave(ctx, playerID)
	if err != nil {
		if errors.Is(err, queue.ErrConflict) {
			return Status{}, ErrConflict
		}
		return Status{}, err
	}
	return Status{PlayerID: playerID, Status: status}, nil
}

func (s *Service) Status(ctx context.Context, playerID uuid.UUID) (Status, error) {
	if _, err := s.players.Get(ctx, playerID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return Status{}, ErrPlayerNotFound
		}
		return Status{}, err
	}

	st, err := s.queue.Status(ctx, playerID)
	if err != nil {
		return Status{}, err
	}
	return Status{
		PlayerID: st.PlayerID,
		Status:   st.Status,
		Mode:     st.Mode,
		Region:   st.Region,
		MatchID:  st.MatchID,
	}, nil
}

func (s *Service) GetPlayer(ctx context.Context, playerID uuid.UUID) (player.Player, error) {
	p, err := s.players.Get(ctx, playerID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return player.Player{}, ErrPlayerNotFound
		}
		return player.Player{}, err
	}
	return p, nil
}

func (s *Service) GetMatch(ctx context.Context, matchID uuid.UUID) (match.Match, error) {
	m, err := s.matches.Get(ctx, matchID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return match.Match{}, ErrPlayerNotFound
		}
		return match.Match{}, err
	}
	return m, nil
}
