package queue

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func liveStore(t *testing.T) *Store {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: 15})
	t.Cleanup(func() { _ = rdb.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("redis unavailable: %v", err)
	}
	return New(rdb, time.Hour)
}

func TestReturnToLobbyReleasesOnlyMatchedPlayer(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)

	a := uuid.New()
	b := uuid.New()
	matchID := uuid.New()

	if _, _, err := store.Join(ctx, a, "ranked_5v5", "na", 800, 25); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Join(ctx, b, "ranked_5v5", "na", 860, 27); err != nil {
		t.Fatal(err)
	}
	token := uuid.NewString()
	if err := store.Claim(ctx, matchID, "ranked_5v5", "na", []uuid.UUID{a, b}, token, "test-worker", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := store.Commit(ctx, matchID, token); err != nil {
		t.Fatal(err)
	}

	if err := store.ReturnToLobby(ctx, a); err != nil {
		t.Fatalf("return: %v", err)
	}

	stA, err := store.Status(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if stA.Status != StatusIdle {
		t.Fatalf("returned player status = %s, want IDLE", stA.Status)
	}

	stB, err := store.Status(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if stB.Status != StatusMatched {
		t.Fatalf("other player status = %s, want MATCHED", stB.Status)
	}
	if stB.MatchID != matchID {
		t.Fatalf("other player match_id = %s, want %s", stB.MatchID, matchID)
	}
}

func TestReturnToLobbyIdleIsIdempotent(t *testing.T) {
	store := liveStore(t)
	id := uuid.New()
	if err := store.ReturnToLobby(context.Background(), id); err != nil {
		t.Fatalf("idle return: %v", err)
	}
}

func TestReturnToLobbyQueuedConflicts(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)
	id := uuid.New()

	if _, _, err := store.Join(ctx, id, "ranked_5v5", "na", 800, 25); err != nil {
		t.Fatal(err)
	}
	err := store.ReturnToLobby(ctx, id)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("queued return err = %v, want ErrConflict", err)
	}
}

func TestParseReturnResults(t *testing.T) {
	t.Parallel()
	status, err := parseLeaveResult("OK")
	if err != nil || status != StatusIdle {
		t.Fatalf("OK => %s %v", status, err)
	}
	status, err = parseLeaveResult("IDLE")
	if err != nil || status != StatusIdle {
		t.Fatalf("IDLE => %s %v", status, err)
	}
	if _, err := parseLeaveResult("CONFLICT"); !errors.Is(err, ErrConflict) {
		t.Fatalf("CONFLICT => %v", err)
	}
}
