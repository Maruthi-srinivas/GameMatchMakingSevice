package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type OutboxEvent struct {
	EventID uuid.UUID
	Type    string
	Payload []byte
}

type OutboxRow struct {
	ID      uuid.UUID
	EventID uuid.UUID
	Type    string
	Payload []byte
}

func insertOutbox(ctx context.Context, tx pgx.Tx, events []OutboxEvent) error {
	for _, ev := range events {
		if ev.EventID == uuid.Nil {
			ev.EventID = uuid.New()
		}
		if ev.Type == "" || len(ev.Payload) == 0 {
			continue
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO outbox (id, event_id, type, payload)
			VALUES ($1, $2, $3, $4::jsonb)
		`, uuid.New(), ev.EventID, ev.Type, ev.Payload)
		if err != nil {
			return fmt.Errorf("insert outbox %s: %w", ev.Type, err)
		}
	}
	return nil
}

func (r *MatchRepo) ListUnpublished(ctx context.Context, limit int) ([]OutboxRow, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, event_id, type, payload
		FROM outbox
		WHERE published_at IS NULL
		ORDER BY created_at
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("list outbox: %w", err)
	}
	defer rows.Close()

	var out []OutboxRow
	for rows.Next() {
		var row OutboxRow
		if err := rows.Scan(&row.ID, &row.EventID, &row.Type, &row.Payload); err != nil {
			return nil, fmt.Errorf("scan outbox: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *MatchRepo) MarkPublished(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE outbox SET published_at = $2 WHERE id = $1 AND published_at IS NULL
	`, id, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("mark outbox published: %w", err)
	}
	return nil
}
