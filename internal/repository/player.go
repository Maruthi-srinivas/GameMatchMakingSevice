package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"bematchservice/internal/player"
)

type PlayerRepo struct {
	pool *pgxpool.Pool
}

func NewPlayerRepo(pool *pgxpool.Pool) *PlayerRepo {
	return &PlayerRepo{pool: pool}
}

func (r *PlayerRepo) Get(ctx context.Context, id uuid.UUID) (player.Player, error) {
	const q = `
		SELECT id, username, rating, region, latency_ms, created_at
		FROM players
		WHERE id = $1
	`
	var p player.Player
	err := r.pool.QueryRow(ctx, q, id).Scan(&p.ID, &p.Username, &p.Rating, &p.Region, &p.LatencyMs, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return player.Player{}, ErrNotFound
	}
	if err != nil {
		return player.Player{}, fmt.Errorf("get player: %w", err)
	}
	return p, nil
}
