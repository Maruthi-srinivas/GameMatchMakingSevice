package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const idemTTL = 10 * time.Minute

type IdempotencyRecord struct {
	Op       string          `json:"op"`
	PlayerID string          `json:"player_id"`
	Mode     string          `json:"mode,omitempty"`
	Region   string          `json:"region,omitempty"`
	Status   int             `json:"status"`
	Body     json.RawMessage `json:"body"`
}

func idemKey(key string) string {
	return "idem:" + key
}

func (s *Store) IdemGet(ctx context.Context, key string) (IdempotencyRecord, bool, error) {
	raw, err := s.rdb.Get(ctx, idemKey(key)).Bytes()
	if err == redis.Nil {
		return IdempotencyRecord{}, false, nil
	}
	if err != nil {
		return IdempotencyRecord{}, false, fmt.Errorf("get idempotency key: %w", err)
	}
	var rec IdempotencyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return IdempotencyRecord{}, false, fmt.Errorf("parse idempotency record: %w", err)
	}
	return rec, true, nil
}

func (s *Store) IdemSet(ctx context.Context, key string, rec IdempotencyRecord) error {
	payload, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := s.rdb.Set(ctx, idemKey(key), payload, idemTTL).Err(); err != nil {
		return fmt.Errorf("set idempotency key: %w", err)
	}
	return nil
}
