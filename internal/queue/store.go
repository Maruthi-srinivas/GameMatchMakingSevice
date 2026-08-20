package queue

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var (
	ErrConflict   = errors.New("player is not available for this operation")
	ErrClaimFailed = errors.New("failed to claim players")
)

type Store struct {
	rdb *redis.Client
	ttl time.Duration

	join    *redis.Script
	leave   *redis.Script
	claim   *redis.Script
	requeue *redis.Script
}

type State struct {
	PlayerID uuid.UUID
	Status   string
	Mode     string
	Region   string
	MatchID  uuid.UUID
}

type Candidate struct {
	PlayerID   uuid.UUID
	Rating     int
	JoinedAtMs int64
	Mode       string
	Region     string
}

func New(rdb *redis.Client, ttl time.Duration) *Store {
	return &Store{
		rdb:     rdb,
		ttl:     ttl,
		join:    redis.NewScript(joinLua),
		leave:   redis.NewScript(leaveLua),
		claim:   redis.NewScript(claimLua),
		requeue: redis.NewScript(requeueLua),
	}
}

func NewClient(addr string) *redis.Client {
	return redis.NewClient(&redis.Options{Addr: addr})
}

func QueueKey(mode, region string) string {
	return "queue:" + mode + ":" + region
}

func stateKey(playerID uuid.UUID) string {
	return "player_state:" + playerID.String()
}

func entryKey(playerID uuid.UUID) string {
	return "queue_entry:" + playerID.String()
}

func (s *Store) Ping(ctx context.Context) error {
	return s.rdb.Ping(ctx).Err()
}

func (s *Store) Join(ctx context.Context, playerID uuid.UUID, mode, region string, rating int) (status string, idempotent bool, err error) {
	joinedAt := time.Now().UnixMilli()
	res, err := s.join.Run(ctx, s.rdb, []string{
		stateKey(playerID),
		QueueKey(mode, region),
		entryKey(playerID),
	}, playerID.String(), mode, region, strconv.Itoa(rating), strconv.FormatInt(joinedAt, 10), int(s.ttl.Seconds())).Text()
	if err != nil {
		return "", false, fmt.Errorf("join script: %w", err)
	}
	switch res {
	case joinResultOK:
		return StatusQueued, false, nil
	case joinResultIdempotent:
		return StatusQueued, true, nil
	case joinResultConflict:
		return "", false, ErrConflict
	default:
		return "", false, fmt.Errorf("unexpected join result %q", res)
	}
}

func (s *Store) Leave(ctx context.Context, playerID uuid.UUID) (string, error) {
	res, err := s.leave.Run(ctx, s.rdb, []string{
		stateKey(playerID),
		entryKey(playerID),
	}, playerID.String()).Text()
	if err != nil {
		return "", fmt.Errorf("leave script: %w", err)
	}
	switch res {
	case leaveResultOK:
		return StatusIdle, nil
	case leaveResultIdle:
		return StatusIdle, nil
	case leaveResultConflict:
		return "", ErrConflict
	default:
		return "", fmt.Errorf("unexpected leave result %q", res)
	}
}

func (s *Store) Status(ctx context.Context, playerID uuid.UUID) (State, error) {
	vals, err := s.rdb.HGetAll(ctx, stateKey(playerID)).Result()
	if err != nil {
		return State{}, fmt.Errorf("get player state: %w", err)
	}
	if len(vals) == 0 {
		return State{PlayerID: playerID, Status: StatusIdle}, nil
	}

	st := State{
		PlayerID: playerID,
		Status:   vals["status"],
		Mode:     vals["mode"],
		Region:   vals["region"],
	}
	if st.Status == "" {
		st.Status = StatusIdle
	}
	if raw := vals["match_id"]; raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return State{}, fmt.Errorf("parse match_id: %w", err)
		}
		st.MatchID = id
	}
	return st, nil
}

func (s *Store) QueueSize(ctx context.Context, mode, region string) (int64, error) {
	n, err := s.rdb.ZCard(ctx, QueueKey(mode, region)).Result()
	if err != nil {
		return 0, fmt.Errorf("queue size: %w", err)
	}
	return n, nil
}

func (s *Store) Candidates(ctx context.Context, mode, region string, window int) ([]Candidate, error) {
	if window <= 0 {
		window = 30
	}
	zs, err := s.rdb.ZRangeWithScores(ctx, QueueKey(mode, region), 0, int64(window-1)).Result()
	if err != nil {
		return nil, fmt.Errorf("zrange candidates: %w", err)
	}

	out := make([]Candidate, 0, len(zs))
	for _, z := range zs {
		pidStr, ok := z.Member.(string)
		if !ok {
			continue
		}
		pid, err := uuid.Parse(pidStr)
		if err != nil {
			continue
		}
		entry, err := s.rdb.HGetAll(ctx, entryKey(pid)).Result()
		if err != nil {
			return nil, fmt.Errorf("queue entry %s: %w", pid, err)
		}
		if len(entry) == 0 {
			continue
		}
		rating, _ := strconv.Atoi(entry["rating"])
		joined, _ := strconv.ParseInt(entry["joined_at"], 10, 64)
		if joined == 0 {
			joined = int64(z.Score)
		}
		entryMode := entry["mode"]
		entryRegion := entry["region"]
		if entryMode == "" {
			entryMode = mode
		}
		if entryRegion == "" {
			entryRegion = region
		}
		out = append(out, Candidate{
			PlayerID:   pid,
			Rating:     rating,
			JoinedAtMs: joined,
			Mode:       entryMode,
			Region:     entryRegion,
		})
	}
	return out, nil
}

func (s *Store) Claim(ctx context.Context, matchID uuid.UUID, mode, region string, playerIDs []uuid.UUID) error {
	args := make([]any, 0, 1+len(playerIDs))
	args = append(args, matchID.String())
	for _, id := range playerIDs {
		args = append(args, id.String())
	}
	ok, err := s.claim.Run(ctx, s.rdb, []string{QueueKey(mode, region)}, args...).Int()
	if err != nil {
		return fmt.Errorf("claim script: %w", err)
	}
	if ok != 1 {
		return ErrClaimFailed
	}
	return nil
}

func (s *Store) Requeue(ctx context.Context, cands []Candidate) error {
	if len(cands) == 0 {
		return nil
	}
	args := make([]any, 0, 1+len(cands)*5)
	args = append(args, int(s.ttl.Seconds()))
	for _, c := range cands {
		args = append(args, c.PlayerID.String(), c.Mode, c.Region, strconv.Itoa(c.Rating), strconv.FormatInt(c.JoinedAtMs, 10))
	}
	if err := s.requeue.Run(ctx, s.rdb, []string{}, args...).Err(); err != nil {
		return fmt.Errorf("requeue script: %w", err)
	}
	return nil
}
