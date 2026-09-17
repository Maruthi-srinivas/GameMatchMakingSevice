package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"bematchservice/internal/party"
)

type PartyRepo struct {
	pool *pgxpool.Pool
}

func NewPartyRepo(pool *pgxpool.Pool) *PartyRepo {
	return &PartyRepo{pool: pool}
}

func (r *PartyRepo) Create(ctx context.Context, leaderID uuid.UUID) (party.Party, error) {
	id := uuid.New()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return party.Party{}, fmt.Errorf("begin party tx: %w", err)
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO parties (id, leader_id, status)
		VALUES ($1, $2, $3)
	`, id, leaderID, party.StatusOpen)
	if err != nil {
		return party.Party{}, fmt.Errorf("insert party: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO party_members (party_id, player_id)
		VALUES ($1, $2)
	`, id, leaderID)
	if err != nil {
		return party.Party{}, fmt.Errorf("insert leader member: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return party.Party{}, fmt.Errorf("commit party: %w", err)
	}
	return r.Get(ctx, id)
}

func (r *PartyRepo) Get(ctx context.Context, id uuid.UUID) (party.Party, error) {
	const q = `
		SELECT p.id, p.leader_id, p.status, p.created_at,
		       pm.player_id, pl.username, pl.rating, pl.latency_ms
		FROM parties p
		JOIN party_members pm ON pm.party_id = p.id
		JOIN players pl ON pl.id = pm.player_id
		WHERE p.id = $1
		ORDER BY CASE WHEN pm.player_id = p.leader_id THEN 0 ELSE 1 END, pl.username
	`
	rows, err := r.pool.Query(ctx, q, id)
	if err != nil {
		return party.Party{}, fmt.Errorf("get party: %w", err)
	}
	defer rows.Close()

	var p party.Party
	found := false
	for rows.Next() {
		var m party.Member
		err := rows.Scan(&p.ID, &p.LeaderID, &p.Status, &p.CreatedAt, &m.PlayerID, &m.Username, &m.Rating, &m.LatencyMs)
		if err != nil {
			return party.Party{}, fmt.Errorf("scan party: %w", err)
		}
		p.Members = append(p.Members, m)
		found = true
	}
	if err := rows.Err(); err != nil {
		return party.Party{}, fmt.Errorf("party rows: %w", err)
	}
	if !found {
		return party.Party{}, ErrNotFound
	}
	return p, nil
}

func (r *PartyRepo) ActiveByPlayer(ctx context.Context, playerID uuid.UUID) (party.Party, error) {
	const q = `
		SELECT p.id
		FROM parties p
		JOIN party_members pm ON pm.party_id = p.id
		WHERE pm.player_id = $1 AND p.status IN ('OPEN', 'QUEUED')
		LIMIT 1
	`
	var id uuid.UUID
	err := r.pool.QueryRow(ctx, q, playerID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return party.Party{}, ErrNotFound
	}
	if err != nil {
		return party.Party{}, fmt.Errorf("active party: %w", err)
	}
	return r.Get(ctx, id)
}

func (r *PartyRepo) AddMember(ctx context.Context, partyID, playerID uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO party_members (party_id, player_id)
		VALUES ($1, $2)
	`, partyID, playerID)
	if err != nil {
		return fmt.Errorf("add party member: %w", err)
	}
	return nil
}

func (r *PartyRepo) RemoveMember(ctx context.Context, partyID, playerID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM party_members
		WHERE party_id = $1 AND player_id = $2
	`, partyID, playerID)
	if err != nil {
		return fmt.Errorf("remove party member: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PartyRepo) SetStatus(ctx context.Context, id uuid.UUID, status string) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE parties SET status = $2 WHERE id = $1
	`, id, status)
	if err != nil {
		return fmt.Errorf("set party status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PartyRepo) Disband(ctx context.Context, id uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin disband: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM party_members WHERE party_id = $1`, id); err != nil {
		return fmt.Errorf("delete members: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE parties SET status = $2 WHERE id = $1`, id, party.StatusDisbanded); err != nil {
		return fmt.Errorf("disband party: %w", err)
	}
	return tx.Commit(ctx)
}

func (r *PartyRepo) SetStatusMany(ctx context.Context, ids []uuid.UUID, status string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE parties SET status = $2 WHERE id = ANY($1)
	`, ids, status)
	if err != nil {
		return fmt.Errorf("set party status many: %w", err)
	}
	return nil
}

func (r *PartyRepo) SetMatchedLeaders(ctx context.Context, playerIDs []uuid.UUID, status string) error {
	if len(playerIDs) == 0 {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE parties SET status = $2
		WHERE status = $3 AND leader_id = ANY($1)
	`, playerIDs, status, party.StatusMatched)
	if err != nil {
		return fmt.Errorf("set matched leaders: %w", err)
	}
	return nil
}
