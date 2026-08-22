package queue

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func joinPair(t *testing.T, store *Store, mode, region string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	a := uuid.New()
	b := uuid.New()
	if _, _, err := store.Join(ctx, a, mode, region, 800, 25); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Join(ctx, b, mode, region, 860, 27); err != nil {
		t.Fatal(err)
	}
	return a, b
}

func TestClaimFirstWinsSecondFails(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)
	mode, region := "test_v6_dual", uuid.NewString()[:8]
	a, b := joinPair(t, store, mode, region)
	ids := []uuid.UUID{a, b}
	matchA := uuid.New()
	matchB := uuid.New()

	if err := store.Claim(ctx, matchA, mode, region, ids, "token-a", "worker-a", 5*time.Second); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	err := store.Claim(ctx, matchB, mode, region, ids, "token-b", "worker-b", 5*time.Second)
	if !errors.Is(err, ErrClaimFailed) {
		t.Fatalf("second claim err = %v, want ErrClaimFailed", err)
	}

	st, err := store.Status(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusClaimed {
		t.Fatalf("status = %s, want CLAIMED", st.Status)
	}
	if st.MatchID != matchA {
		t.Fatalf("match_id = %s, want %s", st.MatchID, matchA)
	}
}

func TestClaimExpireRequeuesAndAllowsOtherToken(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)
	mode, region := "test_v6_expire", uuid.NewString()[:8]
	a, b := joinPair(t, store, mode, region)
	ids := []uuid.UUID{a, b}
	matchA := uuid.New()
	lease := 200 * time.Millisecond

	if err := store.Claim(ctx, matchA, mode, region, ids, "token-a", "worker-a", lease); err != nil {
		t.Fatal(err)
	}

	time.Sleep(lease + 150*time.Millisecond)
	n, err := store.SweepExpired(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Fatalf("sweep expired %d, want at least 1", n)
	}

	st, err := store.Status(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusQueued {
		t.Fatalf("after expire status = %s, want QUEUED", st.Status)
	}

	matchB := uuid.New()
	if err := store.Claim(ctx, matchB, mode, region, ids, "token-b", "worker-b", 5*time.Second); err != nil {
		t.Fatalf("reclaim after expire: %v", err)
	}
	st, err = store.Status(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusClaimed || st.MatchID != matchB {
		t.Fatalf("reclaim status=%s match=%s, want CLAIMED %s", st.Status, st.MatchID, matchB)
	}
}

func TestCommitSetsMatchedAndReturnReleasesOne(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)
	mode, region := "test_v6_commit", uuid.NewString()[:8]
	a, b := joinPair(t, store, mode, region)
	matchID := uuid.New()
	token := uuid.NewString()

	if err := store.Claim(ctx, matchID, mode, region, []uuid.UUID{a, b}, token, "worker-a", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := store.Commit(ctx, matchID, token); err != nil {
		t.Fatal(err)
	}

	stA, err := store.Status(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if stA.Status != StatusMatched {
		t.Fatalf("status = %s, want MATCHED", stA.Status)
	}

	if err := store.ReturnToLobby(ctx, a); err != nil {
		t.Fatal(err)
	}
	stA, err = store.Status(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if stA.Status != StatusIdle {
		t.Fatalf("returned status = %s, want IDLE", stA.Status)
	}
	stB, err := store.Status(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if stB.Status != StatusMatched || stB.MatchID != matchID {
		t.Fatalf("other player status=%s match=%s, want MATCHED %s", stB.Status, stB.MatchID, matchID)
	}
}

func TestJoinLeaveReturnConflictWhileClaimed(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)
	mode, region := "test_v6_conflict", uuid.NewString()[:8]
	a, b := joinPair(t, store, mode, region)
	matchID := uuid.New()

	if err := store.Claim(ctx, matchID, mode, region, []uuid.UUID{a, b}, "token-a", "worker-a", 5*time.Second); err != nil {
		t.Fatal(err)
	}

	if _, _, err := store.Join(ctx, a, mode, region, 800, 25); !errors.Is(err, ErrConflict) {
		t.Fatalf("join while claimed err = %v, want ErrConflict", err)
	}
	if _, err := store.Leave(ctx, a); !errors.Is(err, ErrConflict) {
		t.Fatalf("leave while claimed err = %v, want ErrConflict", err)
	}
	if err := store.ReturnToLobby(ctx, a); !errors.Is(err, ErrConflict) {
		t.Fatalf("return while claimed err = %v, want ErrConflict", err)
	}
}

func TestIdempotencyKeyReplay(t *testing.T) {
	ctx := context.Background()
	store := liveStore(t)
	key := "idem-" + uuid.NewString()
	rec := IdempotencyRecord{
		Op:       "join",
		PlayerID: uuid.NewString(),
		Mode:     "ranked_5v5",
		Region:   "na",
		Status:   200,
		Body:     json.RawMessage(`{"status":"QUEUED"}`),
	}
	if err := store.IdemSet(ctx, key, rec); err != nil {
		t.Fatal(err)
	}

	got, ok, err := store.IdemGet(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected stored idempotency record")
	}
	if got.Op != rec.Op || got.PlayerID != rec.PlayerID || got.Mode != rec.Mode || got.Region != rec.Region || got.Status != rec.Status {
		t.Fatalf("replay fingerprint mismatch: %+v", got)
	}
	if string(got.Body) != string(rec.Body) {
		t.Fatalf("replay body = %s, want %s", got.Body, rec.Body)
	}

	other, ok, err := store.IdemGet(ctx, "missing-"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("missing key returned %+v", other)
	}
}
