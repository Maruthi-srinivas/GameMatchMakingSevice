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

type MatchRepo struct {
	pool *pgxpool.Pool
}

func NewMatchRepo(pool *pgxpool.Pool) *MatchRepo {
	return &MatchRepo{pool: pool}
}

type NewMatchPlayer struct {
	PlayerID      uuid.UUID
	Team          int
	RatingAtMatch int
}

func (r *MatchRepo) Create(ctx context.Context, m match.Match, players []NewMatchPlayer) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin match tx: %w", err)
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO matches (id, game_mode, region, status, quality_score, rating_spread, team_delta, avg_latency_ms, latency_spread)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, m.ID, m.GameMode, m.Region, m.Status, m.QualityScore, m.RatingSpread, m.TeamDelta, m.AvgLatencyMs, m.LatencySpread)
	if err != nil {
		return fmt.Errorf("insert match: %w", err)
	}

	for _, p := range players {
		_, err = tx.Exec(ctx, `
			INSERT INTO match_players (match_id, player_id, team, rating_at_match)
			VALUES ($1, $2, $3, $4)
		`, m.ID, p.PlayerID, p.Team, p.RatingAtMatch)
		if err != nil {
			return fmt.Errorf("insert match player %s: %w", p.PlayerID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit match tx: %w", err)
	}
	return nil
}

func (r *MatchRepo) Get(ctx context.Context, id uuid.UUID) (match.Match, error) {
	const q = `
		SELECT
			m.id, m.game_mode, m.region, m.status, m.created_at,
			m.quality_score, m.rating_spread, m.team_delta, m.avg_latency_ms, m.latency_spread,
			mp.player_id, mp.team, mp.rating_at_match, p.username
		FROM matches m
		JOIN match_players mp ON mp.match_id = m.id
		JOIN players p ON p.id = mp.player_id
		WHERE m.id = $1
		ORDER BY mp.team, p.username
	`

	rows, err := r.pool.Query(ctx, q, id)
	if err != nil {
		return match.Match{}, fmt.Errorf("get match: %w", err)
	}
	defer rows.Close()

	var m match.Match
	found := false
	for rows.Next() {
		var mp match.Player
		err := rows.Scan(
			&m.ID, &m.GameMode, &m.Region, &m.Status, &m.CreatedAt,
			&m.QualityScore, &m.RatingSpread, &m.TeamDelta, &m.AvgLatencyMs, &m.LatencySpread,
			&mp.PlayerID, &mp.Team, &mp.RatingAtMatch, &mp.Username,
		)
		if err != nil {
			return match.Match{}, fmt.Errorf("scan match: %w", err)
		}
		m.Players = append(m.Players, mp)
		found = true
	}
	if err := rows.Err(); err != nil {
		return match.Match{}, fmt.Errorf("match rows: %w", err)
	}
	if !found {
		return match.Match{}, ErrNotFound
	}
	return m, nil
}

func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, pgx.ErrNoRows)
}
