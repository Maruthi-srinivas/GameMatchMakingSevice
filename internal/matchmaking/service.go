package matchmaking

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"bematchservice/internal/match"
	"bematchservice/internal/notification"
	"bematchservice/internal/party"
	"bematchservice/internal/player"
	"bematchservice/internal/queue"
	"bematchservice/internal/repository"
)

var (
	ErrPlayerNotFound      = errors.New("player not found")
	ErrConflict            = errors.New("player cannot perform this action in the current state")
	ErrPartyNotFound       = errors.New("party not found")
	ErrNotLeader           = errors.New("only the party leader can perform this action")
	ErrPartyFull           = errors.New("party is full")
	ErrPartyTooLarge       = errors.New("party larger than 5 cannot queue")
	ErrPartyNotOpen        = errors.New("party is not open")
	ErrAlreadyInParty      = errors.New("player already in a party")
	ErrMemberCannotLeave   = errors.New("party members cannot leave the queue independently")
	ErrMemberCannotJoin    = errors.New("party members must be queued by the leader")
	ErrStillQueued         = errors.New("player is still queued")
	ErrIdempotencyConflict = errors.New("idempotency key reused with a different request")
	ErrNotInMatch          = errors.New("player is not in this match")
	ErrMatchNotReady       = errors.New("match is not in a state for this action")
)

type EventPublisher interface {
	Publish(ctx context.Context, ev notification.Event) error
}

type Service struct {
	players *repository.PlayerRepo
	matches *repository.MatchRepo
	parties *repository.PartyRepo
	queue   *queue.Store
	bus     EventPublisher
	life    *Lifecycle
}

func NewService(players *repository.PlayerRepo, matches *repository.MatchRepo, parties *repository.PartyRepo, q *queue.Store, bus EventPublisher, life *Lifecycle) *Service {
	return &Service{players: players, matches: matches, parties: parties, queue: q, bus: bus, life: life}
}

type Status struct {
	PlayerID         uuid.UUID
	Status           string
	Mode             string
	Region           string
	MatchID          uuid.UUID
	PartyID          uuid.UUID
	MatchStatus      string
	ServerID         string
	ServerHost       string
	ServerPort       int
	ConnectionToken  string
	AcceptDeadlineAt *time.Time
}

func (s *Service) Join(ctx context.Context, playerID uuid.UUID, mode, region string) (Status, error) {
	p, err := s.players.Get(ctx, playerID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return Status{}, ErrPlayerNotFound
		}
		return Status{}, err
	}

	active, err := s.parties.ActiveByPlayer(ctx, playerID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return Status{}, err
	}
	inParty := err == nil

	if inParty && !active.IsLeader(playerID) {
		return Status{}, ErrMemberCannotJoin
	}

	members := []queue.JoinMember{{PlayerID: p.ID, Rating: p.Rating, LatencyMs: p.LatencyMs}}
	partyID := uuid.Nil
	if inParty {
		if active.Size() > MaxPartySize {
			return Status{}, ErrPartyTooLarge
		}
		members = members[:0]
		for _, m := range active.Members {
			members = append(members, queue.JoinMember{PlayerID: m.PlayerID, Rating: m.Rating, LatencyMs: m.LatencyMs})
		}
		partyID = active.ID
	}

	status, _, err := s.queue.JoinParty(ctx, members, mode, region, partyID)
	if err != nil {
		if errors.Is(err, queue.ErrConflict) {
			return Status{}, ErrConflict
		}
		return Status{}, err
	}

	if inParty {
		if err := s.parties.SetStatus(ctx, active.ID, party.StatusQueued); err != nil {
			return Status{}, err
		}
	}

	st := Status{PlayerID: playerID, Status: status, Mode: mode, Region: region, PartyID: partyID}
	s.publishJoin(ctx, members, mode, region, partyID)
	return st, nil
}

func (s *Service) Leave(ctx context.Context, playerID uuid.UUID) (Status, error) {
	if _, err := s.players.Get(ctx, playerID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return Status{}, ErrPlayerNotFound
		}
		return Status{}, err
	}

	active, err := s.parties.ActiveByPlayer(ctx, playerID)
	inParty := err == nil
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return Status{}, err
	}

	ids := []uuid.UUID{playerID}
	mode, region := "", ""
	if st, err := s.queue.Status(ctx, playerID); err == nil {
		mode, region = st.Mode, st.Region
	}
	if inParty {
		if active.Status == party.StatusQueued && !active.IsLeader(playerID) {
			return Status{}, ErrMemberCannotLeave
		}
		if active.IsLeader(playerID) {
			ids = active.MemberIDs()
		}
	}

	_, err = s.queue.LeaveMany(ctx, ids)
	if err != nil {
		if errors.Is(err, queue.ErrConflict) {
			return Status{}, ErrConflict
		}
		return Status{}, err
	}

	if inParty && active.IsLeader(playerID) && active.Status == party.StatusQueued {
		if err := s.parties.SetStatus(ctx, active.ID, party.StatusOpen); err != nil {
			return Status{}, err
		}
	}

	s.publishQueueUpdated(ctx, mode, region)

	partyID := uuid.Nil
	if inParty {
		partyID = active.ID
	}
	return Status{PlayerID: playerID, Status: queue.StatusIdle, PartyID: partyID}, nil
}

func (s *Service) ReturnToLobby(ctx context.Context, playerID uuid.UUID) (Status, error) {
	if _, err := s.players.Get(ctx, playerID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return Status{}, ErrPlayerNotFound
		}
		return Status{}, err
	}
	if err := s.queue.ReturnToLobby(ctx, playerID); err != nil {
		if errors.Is(err, queue.ErrConflict) {
			return Status{}, ErrStillQueued
		}
		return Status{}, err
	}
	return Status{PlayerID: playerID, Status: queue.StatusIdle}, nil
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
	out := Status{
		PlayerID: st.PlayerID,
		Status:   st.Status,
		Mode:     st.Mode,
		Region:   st.Region,
		MatchID:  st.MatchID,
		PartyID:  st.PartyID,
	}
	if out.PartyID == uuid.Nil {
		if p, err := s.parties.ActiveByPlayer(ctx, playerID); err == nil {
			out.PartyID = p.ID
		}
	}
	if out.MatchID != uuid.Nil {
		if m, err := s.matches.Get(ctx, out.MatchID); err == nil {
			out.MatchStatus = m.Status
			out.ServerID = m.ServerID
			out.ServerHost = m.ServerHost
			out.ServerPort = m.ServerPort
			out.ConnectionToken = m.ConnectionToken
			out.AcceptDeadlineAt = m.AcceptDeadlineAt
		}
	}
	return out, nil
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

func (s *Service) AcceptMatch(ctx context.Context, matchID, playerID uuid.UUID) (match.Match, error) {
	if _, err := s.players.Get(ctx, playerID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return match.Match{}, ErrPlayerNotFound
		}
		return match.Match{}, err
	}
	if s.life == nil {
		return match.Match{}, ErrConflict
	}
	return s.life.Accept(ctx, matchID, playerID)
}

func (s *Service) CancelMatch(ctx context.Context, matchID, playerID uuid.UUID) (match.Match, error) {
	if s.life == nil {
		return match.Match{}, ErrConflict
	}
	return s.life.CancelByPlayer(ctx, matchID, playerID)
}

func (s *Service) CompleteMatch(ctx context.Context, matchID uuid.UUID, winnerTeam int) (match.Match, error) {
	if s.life == nil {
		return match.Match{}, ErrConflict
	}
	return s.life.CompleteByRequest(ctx, matchID, winnerTeam)
}

func (s *Service) CreateParty(ctx context.Context, leaderID uuid.UUID) (party.Party, error) {
	if _, err := s.players.Get(ctx, leaderID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return party.Party{}, ErrPlayerNotFound
		}
		return party.Party{}, err
	}
	if _, err := s.parties.ActiveByPlayer(ctx, leaderID); err == nil {
		return party.Party{}, ErrAlreadyInParty
	} else if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return party.Party{}, err
	}
	return s.parties.Create(ctx, leaderID)
}

func (s *Service) GetParty(ctx context.Context, id uuid.UUID) (party.Party, error) {
	p, err := s.parties.Get(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return party.Party{}, ErrPartyNotFound
		}
		return party.Party{}, err
	}
	return p, nil
}

func (s *Service) AddPartyMember(ctx context.Context, partyID, playerID uuid.UUID) (party.Party, error) {
	p, err := s.GetParty(ctx, partyID)
	if err != nil {
		return party.Party{}, err
	}
	if p.Status != party.StatusOpen {
		return party.Party{}, ErrPartyNotOpen
	}
	if p.Size() >= MaxPartySize {
		return party.Party{}, ErrPartyFull
	}
	if _, err := s.players.Get(ctx, playerID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return party.Party{}, ErrPlayerNotFound
		}
		return party.Party{}, err
	}
	if _, err := s.parties.ActiveByPlayer(ctx, playerID); err == nil {
		return party.Party{}, ErrAlreadyInParty
	} else if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return party.Party{}, err
	}
	if err := s.parties.AddMember(ctx, partyID, playerID); err != nil {
		return party.Party{}, err
	}
	return s.GetParty(ctx, partyID)
}

func (s *Service) RemovePartyMember(ctx context.Context, partyID, actorID, memberID uuid.UUID) (party.Party, error) {
	p, err := s.GetParty(ctx, partyID)
	if err != nil {
		return party.Party{}, err
	}
	if p.Status == party.StatusQueued {
		return party.Party{}, ErrPartyNotOpen
	}
	if !p.IsLeader(actorID) && actorID != memberID {
		return party.Party{}, ErrNotLeader
	}
	if memberID == p.LeaderID {
		if err := s.parties.Disband(ctx, partyID); err != nil {
			return party.Party{}, err
		}
		p.Status = party.StatusDisbanded
		p.Members = nil
		return p, nil
	}
	if err := s.parties.RemoveMember(ctx, partyID, memberID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return party.Party{}, ErrPlayerNotFound
		}
		return party.Party{}, err
	}
	return s.GetParty(ctx, partyID)
}

func (s *Service) DisbandParty(ctx context.Context, partyID, actorID uuid.UUID) error {
	p, err := s.GetParty(ctx, partyID)
	if err != nil {
		return err
	}
	if !p.IsLeader(actorID) {
		return ErrNotLeader
	}
	if p.Status == party.StatusQueued {
		if _, err := s.queue.LeaveMany(ctx, p.MemberIDs()); err != nil && !errors.Is(err, queue.ErrConflict) {
			return err
		}
	}
	return s.parties.Disband(ctx, partyID)
}

func (s *Service) publishJoin(ctx context.Context, members []queue.JoinMember, mode, region string, partyID uuid.UUID) {
	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.PlayerID.String())
		s.publish(ctx, notification.Event{
			Type:     notification.TypeQueueJoined,
			PlayerID: m.PlayerID.String(),
			GameMode: mode,
			Region:   region,
			PartyID:  uuidString(partyID),
		})
	}
	_ = ids
	s.publishQueueUpdated(ctx, mode, region)
}

func (s *Service) publishQueueUpdated(ctx context.Context, mode, region string) {
	if mode == "" || region == "" {
		return
	}
	size, err := s.queue.QueueSize(ctx, mode, region)
	if err != nil {
		return
	}
	ids, err := s.queue.QueuedIDs(ctx, mode, region)
	if err != nil {
		return
	}
	playerIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		playerIDs = append(playerIDs, id.String())
	}
	s.publish(ctx, notification.Event{
		Type:      notification.TypeQueueUpdated,
		PlayerIDs: playerIDs,
		GameMode:  mode,
		Region:    region,
		QueueSize: size,
	})
}

func (s *Service) publish(ctx context.Context, ev notification.Event) {
	if s.bus == nil {
		return
	}
	_ = s.bus.Publish(ctx, ev)
}

func uuidString(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}
