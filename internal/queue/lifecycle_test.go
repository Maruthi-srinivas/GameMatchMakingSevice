package queue

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestClearPlayersRemovesMatchedState(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)
	a, b := joinPair(t, store, "test_v7_clear", "na")
	ids := []uuid.UUID{a, b}
	matchID := uuid.New()
	if err := store.Claim(ctx, matchID, "test_v7_clear", "na", ids, "tok", "w", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := store.Commit(ctx, matchID, "tok"); err != nil {
		t.Fatal(err)
	}
	if err := store.ClearPlayers(ctx, ids); err != nil {
		t.Fatal(err)
	}
	st, err := store.Status(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusIdle {
		t.Fatalf("status = %s, want IDLE", st.Status)
	}
}

func TestRequeueFromMatched(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)
	mode, region := "test_v7_rq", uuid.NewString()[:8]
	a, b := joinPair(t, store, mode, region)
	ids := []uuid.UUID{a, b}
	matchID := uuid.New()
	if err := store.Claim(ctx, matchID, mode, region, ids, "tok", "w", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := store.Commit(ctx, matchID, "tok"); err != nil {
		t.Fatal(err)
	}
	cands := []Candidate{
		{PlayerID: a, Rating: 800, LatencyMs: 25, JoinedAtMs: time.Now().UnixMilli(), Mode: mode, Region: region},
		{PlayerID: b, Rating: 860, LatencyMs: 27, JoinedAtMs: time.Now().UnixMilli(), Mode: mode, Region: region},
	}
	if err := store.Requeue(ctx, cands); err != nil {
		t.Fatal(err)
	}
	st, err := store.Status(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusQueued {
		t.Fatalf("status = %s, want QUEUED", st.Status)
	}
	n, err := store.QueueSize(ctx, mode, region)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("queue size = %d, want 2", n)
	}
}
