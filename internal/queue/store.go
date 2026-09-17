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
	ErrConflict     = errors.New("player is not available for this operation")
	ErrClaimFailed  = errors.New("failed to claim players")
	ErrCommitFailed = errors.New("failed to commit claim")
)

type Store struct {
	rdb *redis.Client
	ttl time.Duration

	join      *redis.Script
	joinMany  *redis.Script
	leave     *redis.Script
	leaveMany *redis.Script
	claim     *redis.Script
	commit    *redis.Script
	release   *redis.Script
	expire    *redis.Script
	renew     *redis.Script
	requeue   *redis.Script
	ret       *redis.Script
}

type State struct {
	PlayerID uuid.UUID
	Status   string
	Mode     string
	Region   string
	MatchID  uuid.UUID
	PartyID  uuid.UUID
}

type Candidate struct {
	PlayerID   uuid.UUID
	Rating     int
	LatencyMs  int
	JoinedAtMs int64
	Mode       string
	Region     string
	PartyID    uuid.UUID
}

func New(rdb *redis.Client, ttl time.Duration) *Store {
	return &Store{
		rdb:       rdb,
		ttl:       ttl,
		join:      redis.NewScript(joinLua),
		joinMany:  redis.NewScript(joinManyLua),
		leave:     redis.NewScript(leaveLua),
		leaveMany: redis.NewScript(leaveManyLua),
		claim:     redis.NewScript(claimLua),
		commit:    redis.NewScript(commitLua),
		release:   redis.NewScript(releaseLua),
		expire:    redis.NewScript(expireLua),
		renew:     redis.NewScript(renewLua),
		requeue:   redis.NewScript(requeueLua),
		ret:       redis.NewScript(returnLua),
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

func (s *Store) Join(ctx context.Context, playerID uuid.UUID, mode, region string, rating, latencyMs int) (status string, idempotent bool, err error) {
	return s.JoinParty(ctx, []JoinMember{{PlayerID: playerID, Rating: rating, LatencyMs: latencyMs}}, mode, region, uuid.Nil)
}

type JoinMember struct {
	PlayerID  uuid.UUID
	Rating    int
	LatencyMs int
}

func (s *Store) JoinParty(ctx context.Context, members []JoinMember, mode, region string, partyID uuid.UUID) (status string, idempotent bool, err error) {
	if len(members) == 0 {
		return StatusIdle, false, fmt.Errorf("no members to join")
	}
	joinedAt := time.Now().UnixMilli()
	partyStr := ""
	if partyID != uuid.Nil {
		partyStr = partyID.String()
	}

	if len(members) == 1 {
		m := members[0]
		res, err := s.join.Run(ctx, s.rdb, []string{
			stateKey(m.PlayerID),
			QueueKey(mode, region),
			entryKey(m.PlayerID),
		}, m.PlayerID.String(), mode, region, strconv.Itoa(m.Rating), strconv.FormatInt(joinedAt, 10), int(s.ttl.Seconds()), partyStr, strconv.Itoa(m.LatencyMs)).Text()
		if err != nil {
			return "", false, fmt.Errorf("join script: %w", err)
		}
		return parseJoinResult(res)
	}

	args := []any{int(s.ttl.Seconds()), mode, region, strconv.FormatInt(joinedAt, 10), partyStr, len(members)}
	for _, m := range members {
		args = append(args, m.PlayerID.String(), strconv.Itoa(m.Rating), strconv.Itoa(m.LatencyMs))
	}
	res, err := s.joinMany.Run(ctx, s.rdb, []string{}, args...).Text()
	if err != nil {
		return "", false, fmt.Errorf("join many script: %w", err)
	}
	return parseJoinResult(res)
}

func parseJoinResult(res string) (string, bool, error) {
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
	return s.LeaveMany(ctx, []uuid.UUID{playerID})
}

func (s *Store) LeaveMany(ctx context.Context, playerIDs []uuid.UUID) (string, error) {
	if len(playerIDs) == 0 {
		return StatusIdle, nil
	}
	if len(playerIDs) == 1 {
		res, err := s.leave.Run(ctx, s.rdb, []string{
			stateKey(playerIDs[0]),
			entryKey(playerIDs[0]),
		}, playerIDs[0].String()).Text()
		if err != nil {
			return "", fmt.Errorf("leave script: %w", err)
		}
		return parseLeaveResult(res)
	}
	args := make([]any, 0, len(playerIDs))
	for _, id := range playerIDs {
		args = append(args, id.String())
	}
	res, err := s.leaveMany.Run(ctx, s.rdb, []string{}, args...).Text()
	if err != nil {
		return "", fmt.Errorf("leave many script: %w", err)
	}
	return parseLeaveResult(res)
}

func parseLeaveResult(res string) (string, error) {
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

func (s *Store) ReturnToLobby(ctx context.Context, playerID uuid.UUID) error {
	res, err := s.ret.Run(ctx, s.rdb, []string{
		stateKey(playerID),
		entryKey(playerID),
	}).Text()
	if err != nil {
		return fmt.Errorf("return script: %w", err)
	}
	_, err = parseLeaveResult(res)
	return err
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
	if raw := vals["party_id"]; raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return State{}, fmt.Errorf("parse party_id: %w", err)
		}
		st.PartyID = id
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

func (s *Store) ClaimedCount(ctx context.Context) (int64, error) {
	n, err := s.rdb.ZCard(ctx, claimsExpiringKey).Result()
	if err != nil {
		return 0, fmt.Errorf("claimed count: %w", err)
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
		latency, _ := strconv.Atoi(entry["latency"])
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
			LatencyMs:  latency,
			JoinedAtMs: joined,
			Mode:       entryMode,
			Region:     entryRegion,
			PartyID:    parseOptionalUUID(entry["party_id"]),
		})
	}
	return out, nil
}

func (s *Store) Claim(ctx context.Context, matchID uuid.UUID, mode, region string, playerIDs []uuid.UUID, token, workerID string, lease time.Duration) error {
	if token == "" {
		token = uuid.NewString()
	}
	if workerID == "" {
		workerID = "worker"
	}
	if lease <= 0 {
		lease = 5 * time.Second
	}
	expireAt := time.Now().Add(lease).UnixMilli()
	args := make([]any, 0, 5+len(playerIDs))
	args = append(args, matchID.String(), token, workerID, strconv.FormatInt(expireAt, 10), int(s.ttl.Seconds()))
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

func (s *Store) Commit(ctx context.Context, matchID uuid.UUID, token string) error {
	ok, err := s.commit.Run(ctx, s.rdb, []string{}, matchID.String(), token).Int()
	if err != nil {
		return fmt.Errorf("commit script: %w", err)
	}
	if ok != 1 {
		return ErrCommitFailed
	}
	return nil
}

func (s *Store) Release(ctx context.Context, matchID uuid.UUID, token string) error {
	ok, err := s.release.Run(ctx, s.rdb, []string{}, matchID.String(), token, int(s.ttl.Seconds())).Int()
	if err != nil {
		return fmt.Errorf("release script: %w", err)
	}
	if ok != 1 {
		return ErrClaimFailed
	}
	return nil
}

func (s *Store) Renew(ctx context.Context, matchID uuid.UUID, token string, lease time.Duration) error {
	if lease <= 0 {
		lease = 5 * time.Second
	}
	expireAt := time.Now().Add(lease).UnixMilli()
	ok, err := s.renew.Run(ctx, s.rdb, []string{}, matchID.String(), token, strconv.FormatInt(expireAt, 10)).Int()
	if err != nil {
		return fmt.Errorf("renew script: %w", err)
	}
	if ok != 1 {
		return ErrClaimFailed
	}
	return nil
}

func (s *Store) SweepExpired(ctx context.Context, now time.Time) (int, error) {
	ids, err := s.rdb.ZRangeByScore(ctx, claimsExpiringKey, &redis.ZRangeBy{
		Min: "-inf",
		Max: strconv.FormatInt(now.UnixMilli(), 10),
	}).Result()
	if err != nil {
		return 0, fmt.Errorf("list expired claims: %w", err)
	}
	n := 0
	ttl := int(s.ttl.Seconds())
	nowMs := strconv.FormatInt(now.UnixMilli(), 10)
	for _, id := range ids {
		ok, err := s.expire.Run(ctx, s.rdb, []string{}, id, nowMs, ttl).Int()
		if err != nil {
			return n, fmt.Errorf("expire claim %s: %w", id, err)
		}
		if ok == 1 {
			n++
		}
	}
	return n, nil
}

func (s *Store) ClearPlayers(ctx context.Context, playerIDs []uuid.UUID) error {
	if len(playerIDs) == 0 {
		return nil
	}
	pipe := s.rdb.Pipeline()
	for _, id := range playerIDs {
		pipe.Del(ctx, stateKey(id), entryKey(id))
	}
	_, err := pipe.Exec(ctx)
	if err != nil {
		return fmt.Errorf("clear players: %w", err)
	}
	return nil
}

func (s *Store) Requeue(ctx context.Context, cands []Candidate) error {
	if len(cands) == 0 {
		return nil
	}
	args := make([]any, 0, 1+len(cands)*7)
	args = append(args, int(s.ttl.Seconds()))
	for _, c := range cands {
		args = append(args, c.PlayerID.String(), c.Mode, c.Region, strconv.Itoa(c.Rating), strconv.FormatInt(c.JoinedAtMs, 10), partyIDString(c.PartyID), strconv.Itoa(c.LatencyMs))
	}
	if err := s.requeue.Run(ctx, s.rdb, []string{}, args...).Err(); err != nil {
		return fmt.Errorf("requeue script: %w", err)
	}
	return nil
}

func (s *Store) QueuedIDs(ctx context.Context, mode, region string) ([]uuid.UUID, error) {
	members, err := s.rdb.ZRange(ctx, QueueKey(mode, region), 0, -1).Result()
	if err != nil {
		return nil, fmt.Errorf("queued ids: %w", err)
	}
	out := make([]uuid.UUID, 0, len(members))
	for _, raw := range members {
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}

func parseOptionalUUID(raw string) uuid.UUID {
	if raw == "" {
		return uuid.Nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil
	}
	return id
}

func partyIDString(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}
