package repository

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
)

func livePool(t *testing.T) *MatchRepo {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := NewPool(ctx, url)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewMatchRepo(pool)
}

func TestAllocateSkipLockAndRelease(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := NewPool(ctx, url)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	t.Cleanup(pool.Close)

	servers := NewGameServerRepo(pool)
	matchID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO matches (id, game_mode, region, status)
		VALUES ($1, 'ranked_5v5', 'na', 'MATCHED')
	`, matchID); err != nil {
		t.Fatalf("seed match: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `UPDATE game_servers SET match_id = NULL, status = 'AVAILABLE' WHERE match_id = $1`, matchID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM matches WHERE id = $1`, matchID)
	})
	srv, err := servers.Allocate(ctx, matchID, "na")
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if srv.ID == "" || srv.Port == 0 {
		t.Fatalf("empty assignment: %+v", srv)
	}
	again, err := servers.Allocate(ctx, matchID, "na")
	if err != nil {
		t.Fatalf("idempotent allocate: %v", err)
	}
	if again.ID != srv.ID {
		t.Fatalf("second allocate %s, want %s", again.ID, srv.ID)
	}
	if err := servers.Release(ctx, srv.ID); err != nil {
		t.Fatalf("release: %v", err)
	}
}

func TestOutboxInsertAndPublish(t *testing.T) {
	repo := livePool(t)
	ctx := context.Background()
	ev := OutboxEvent{EventID: uuid.New(), Type: "MATCH_FOUND", Payload: []byte(`{"type":"MATCH_FOUND"}`)}
	tx, err := repo.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := insertOutbox(ctx, tx, []OutboxEvent{ev}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListUnpublished(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	var id uuid.UUID
	for _, row := range rows {
		if row.EventID == ev.EventID {
			found = true
			id = row.ID
			break
		}
	}
	if !found {
		t.Fatal("outbox row missing")
	}
	if err := repo.MarkPublished(ctx, id); err != nil {
		t.Fatal(err)
	}
}
