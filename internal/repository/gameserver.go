package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"bematchservice/internal/match"
)

type GameServerRepo struct {
	pool *pgxpool.Pool
}

func NewGameServerRepo(pool *pgxpool.Pool) *GameServerRepo {
	return &GameServerRepo{pool: pool}
}

func (r *GameServerRepo) Allocate(ctx context.Context, matchID uuid.UUID, region string) (match.Server, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return match.Server{}, fmt.Errorf("begin allocate: %w", err)
	}
	defer tx.Rollback(ctx)

	var existing match.Server
	var existingMatch uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT id, host, port, status, COALESCE(match_id, '00000000-0000-0000-0000-000000000000'), COALESCE(region, '')
		FROM game_servers
		WHERE match_id = $1
		LIMIT 1
	`, matchID).Scan(&existing.ID, &existing.Host, &existing.Port, &existing.Status, &existingMatch, &existing.Region)
	if err == nil {
		existing.MatchID = existingMatch
		if err := tx.Commit(ctx); err != nil {
			return match.Server{}, err
		}
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return match.Server{}, fmt.Errorf("lookup existing server: %w", err)
	}

	var srv match.Server
	err = tx.QueryRow(ctx, `
		SELECT id, host, port
		FROM game_servers
		WHERE status = $1
		ORDER BY id
		FOR UPDATE SKIP LOCKED
		LIMIT 1
	`, match.ServerAvailable).Scan(&srv.ID, &srv.Host, &srv.Port)
	if errors.Is(err, pgx.ErrNoRows) {
		return match.Server{}, ErrNotFound
	}
	if err != nil {
		return match.Server{}, fmt.Errorf("pick server: %w", err)
	}

	_, err = tx.Exec(ctx, `
		UPDATE game_servers
		SET status = $2, match_id = $3, region = $4, updated_at = now()
		WHERE id = $1
	`, srv.ID, match.ServerAllocating, matchID, region)
	if err != nil {
		return match.Server{}, fmt.Errorf("mark allocating: %w", err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE game_servers
		SET status = $2, updated_at = now()
		WHERE id = $1
	`, srv.ID, match.ServerActive)
	if err != nil {
		return match.Server{}, fmt.Errorf("mark active: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return match.Server{}, fmt.Errorf("commit allocate: %w", err)
	}
	srv.Status = match.ServerActive
	srv.MatchID = matchID
	srv.Region = region
	return srv, nil
}

func (r *GameServerRepo) Release(ctx context.Context, serverID string) error {
	if serverID == "" {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE game_servers
		SET status = $2, match_id = NULL, region = '', updated_at = now()
		WHERE id = $1
	`, serverID, match.ServerAvailable)
	if err != nil {
		return fmt.Errorf("release server: %w", err)
	}
	return nil
}
