package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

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

func (r *MatchRepo) Create(ctx context.Context, m match.Match, players []NewMatchPlayer, events ...OutboxEvent) error {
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

	if err := insertOutbox(ctx, tx, events); err != nil {
		return err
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
			COALESCE(m.server_id, ''), COALESCE(m.server_host, ''), COALESCE(m.server_port, 0),
			COALESCE(m.connection_token, ''), m.accept_deadline_at, m.started_at, m.completed_at,
			COALESCE(mr.winner_team, 0),
			mp.player_id, mp.team, mp.rating_at_match, p.username, mp.accepted_at
		FROM matches m
		JOIN match_players mp ON mp.match_id = m.id
		JOIN players p ON p.id = mp.player_id
		LEFT JOIN match_results mr ON mr.match_id = m.id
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
			&m.ServerID, &m.ServerHost, &m.ServerPort, &m.ConnectionToken,
			&m.AcceptDeadlineAt, &m.StartedAt, &m.CompletedAt, &m.WinnerTeam,
			&mp.PlayerID, &mp.Team, &mp.RatingAtMatch, &mp.Username, &mp.AcceptedAt,
		)
		if err != nil {
			return match.Match{}, fmt.Errorf("scan match: %w", err)
		}
		mp.Accepted = mp.AcceptedAt != nil
		m.Players = append(m.Players, mp)
		found = true
	}
	if err := rows.Err(); err != nil {
		return match.Match{}, fmt.Errorf("match rows: %w", err)
	}
	if !found {
		return match.Match{}, ErrNotFound
	}
	if m.Status == match.StatusCompleted {
		changes, err := r.ratingChanges(ctx, id)
		if err != nil {
			return match.Match{}, err
		}
		m.RatingChanges = changes
	}
	return m, nil
}

func (r *MatchRepo) ratingChanges(ctx context.Context, matchID uuid.UUID) ([]match.RatingChange, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT player_id, rating_before, rating_after
		FROM rating_history
		WHERE match_id = $1
	`, matchID)
	if err != nil {
		return nil, fmt.Errorf("rating history: %w", err)
	}
	defer rows.Close()
	var out []match.RatingChange
	for rows.Next() {
		var c match.RatingChange
		if err := rows.Scan(&c.PlayerID, &c.RatingBefore, &c.RatingAfter); err != nil {
			return nil, fmt.Errorf("scan rating history: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *MatchRepo) SetStatus(ctx context.Context, id uuid.UUID, status string, events ...OutboxEvent) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE matches SET status = $2 WHERE id = $1`, id, status)
	if err != nil {
		return fmt.Errorf("set match status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := insertOutbox(ctx, tx, events); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *MatchRepo) SetAssignment(ctx context.Context, id uuid.UUID, asg match.Assignment, deadline time.Time, events ...OutboxEvent) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE matches
		SET status = $2, server_id = $3, server_host = $4, server_port = $5,
		    connection_token = $6, accept_deadline_at = $7
		WHERE id = $1
	`, id, match.StatusReady, asg.ServerID, asg.Host, asg.Port, asg.Token, deadline.UTC())
	if err != nil {
		return fmt.Errorf("set assignment: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := insertOutbox(ctx, tx, events); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *MatchRepo) Accept(ctx context.Context, matchID, playerID uuid.UUID) (match.Match, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return match.Match{}, err
	}
	defer tx.Rollback(ctx)

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM matches WHERE id = $1 FOR UPDATE`, matchID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return match.Match{}, ErrNotFound
	}
	if err != nil {
		return match.Match{}, fmt.Errorf("lock match: %w", err)
	}
	if status != match.StatusReady {
		return match.Match{}, ErrConflict
	}

	tag, err := tx.Exec(ctx, `
		UPDATE match_players
		SET accepted_at = COALESCE(accepted_at, now())
		WHERE match_id = $1 AND player_id = $2
	`, matchID, playerID)
	if err != nil {
		return match.Match{}, fmt.Errorf("accept player: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return match.Match{}, ErrNotFound
	}

	var accepted, total int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE accepted_at IS NOT NULL), COUNT(*)
		FROM match_players WHERE match_id = $1
	`, matchID).Scan(&accepted, &total); err != nil {
		return match.Match{}, err
	}
	if total > 0 && accepted >= total {
		if _, err := tx.Exec(ctx, `
			UPDATE matches SET status = $2, started_at = COALESCE(started_at, now())
			WHERE id = $1 AND status = $3
		`, matchID, match.StatusInGame, match.StatusReady); err != nil {
			return match.Match{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return match.Match{}, err
	}
	return r.Get(ctx, matchID)
}

func (r *MatchRepo) Cancel(ctx context.Context, id uuid.UUID, events ...OutboxEvent) (match.Match, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return match.Match{}, err
	}
	defer tx.Rollback(ctx)

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM matches WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return match.Match{}, ErrNotFound
	}
	if err != nil {
		return match.Match{}, err
	}
	if status == match.StatusCompleted || status == match.StatusCancelled || status == match.StatusInGame {
		return match.Match{}, ErrConflict
	}
	if _, err := tx.Exec(ctx, `
		UPDATE matches SET status = $2, completed_at = now() WHERE id = $1
	`, id, match.StatusCancelled); err != nil {
		return match.Match{}, err
	}
	if err := insertOutbox(ctx, tx, events); err != nil {
		return match.Match{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return match.Match{}, err
	}
	return r.Get(ctx, id)
}

func (r *MatchRepo) StartDue(ctx context.Context, now time.Time) ([]match.Match, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT m.id
		FROM matches m
		WHERE m.status = $1
		  AND (
		    (SELECT COUNT(*) FROM match_players mp WHERE mp.match_id = m.id AND mp.accepted_at IS NOT NULL)
		    =
		    (SELECT COUNT(*) FROM match_players mp WHERE mp.match_id = m.id)
		  )
	`, match.StatusReady)
	if err != nil {
		return nil, fmt.Errorf("list ready accepted: %w", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var started []match.Match
	for _, id := range ids {
		tag, err := r.pool.Exec(ctx, `
			UPDATE matches SET status = $2, started_at = COALESCE(started_at, $3)
			WHERE id = $1 AND status = $4
		`, id, match.StatusInGame, now.UTC(), match.StatusReady)
		if err != nil {
			return started, err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		m, err := r.Get(ctx, id)
		if err != nil {
			return started, err
		}
		started = append(started, m)
	}
	return started, nil
}

func (r *MatchRepo) ListReadyExpired(ctx context.Context, now time.Time) ([]match.Match, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id FROM matches
		WHERE status = $1 AND accept_deadline_at IS NOT NULL AND accept_deadline_at <= $2
	`, match.StatusReady, now.UTC())
	if err != nil {
		return nil, fmt.Errorf("list ready expired: %w", err)
	}
	defer rows.Close()
	return r.scanMatchIDs(ctx, rows)
}

func (r *MatchRepo) ListInGameExpired(ctx context.Context, before time.Time) ([]match.Match, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id FROM matches
		WHERE status = $1 AND started_at IS NOT NULL AND started_at <= $2
	`, match.StatusInGame, before.UTC())
	if err != nil {
		return nil, fmt.Errorf("list in-game expired: %w", err)
	}
	defer rows.Close()
	return r.scanMatchIDs(ctx, rows)
}

func (r *MatchRepo) scanMatchIDs(ctx context.Context, rows pgx.Rows) ([]match.Match, error) {
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err := rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	out := make([]match.Match, 0, len(ids))
	for _, id := range ids {
		m, err := r.Get(ctx, id)
		if err != nil {
			return out, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (r *MatchRepo) Complete(ctx context.Context, id uuid.UUID, winnerTeam, delta int, events ...OutboxEvent) (match.Match, error) {
	if winnerTeam != 1 && winnerTeam != 2 {
		return match.Match{}, fmt.Errorf("winner_team must be 1 or 2")
	}
	if delta <= 0 {
		delta = 25
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return match.Match{}, err
	}
	defer tx.Rollback(ctx)

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM matches WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return match.Match{}, ErrNotFound
	}
	if err != nil {
		return match.Match{}, err
	}
	if status == match.StatusCompleted {
		if err := tx.Commit(ctx); err != nil {
			return match.Match{}, err
		}
		return r.Get(ctx, id)
	}
	if status != match.StatusInGame {
		return match.Match{}, ErrConflict
	}

	if _, err := tx.Exec(ctx, `
		UPDATE matches SET status = $2, completed_at = now() WHERE id = $1
	`, id, match.StatusCompleted); err != nil {
		return match.Match{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO match_results (match_id, winner_team, completed_at)
		VALUES ($1, $2, now())
		ON CONFLICT (match_id) DO NOTHING
	`, id, winnerTeam); err != nil {
		return match.Match{}, err
	}

	rows, err := tx.Query(ctx, `
		SELECT mp.player_id, mp.team, p.rating
		FROM match_players mp
		JOIN players p ON p.id = mp.player_id
		WHERE mp.match_id = $1
	`, id)
	if err != nil {
		return match.Match{}, err
	}
	type row struct {
		id     uuid.UUID
		team   int
		rating int
	}
	var members []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.team, &item.rating); err != nil {
			rows.Close()
			return match.Match{}, err
		}
		members = append(members, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return match.Match{}, err
	}

	for _, item := range members {
		after := item.rating - delta
		if item.team == winnerTeam {
			after = item.rating + delta
		}
		if after < 0 {
			after = 0
		}
		if after > 3000 {
			after = 3000
		}
		if _, err := tx.Exec(ctx, `UPDATE players SET rating = $2 WHERE id = $1`, item.id, after); err != nil {
			return match.Match{}, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO rating_history (id, player_id, match_id, rating_before, rating_after)
			VALUES ($1, $2, $3, $4, $5)
		`, uuid.New(), item.id, id, item.rating, after); err != nil {
			return match.Match{}, err
		}
	}

	if err := insertOutbox(ctx, tx, events); err != nil {
		return match.Match{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return match.Match{}, err
	}
	return r.Get(ctx, id)
}

func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, pgx.ErrNoRows)
}
