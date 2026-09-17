package notification

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"bematchservice/internal/repository"
)

type Bus struct {
	rdb *redis.Client
	log *slog.Logger
}

func NewBus(rdb *redis.Client, log *slog.Logger) *Bus {
	return &Bus{rdb: rdb, log: log}
}

func (b *Bus) Publish(ctx context.Context, ev Event) error {
	if b == nil || b.rdb == nil {
		return nil
	}
	if ev.EventID == "" {
		ev.EventID = uuid.NewString()
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return b.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: Stream,
		MaxLen: 10000,
		Approx: true,
		Values: map[string]any{"payload": string(payload)},
	}).Err()
}

func (b *Bus) Subscribe(ctx context.Context, hub *Hub) {
	if b == nil || b.rdb == nil || hub == nil {
		return
	}
	lastID := "0-0"
	recent, err := b.rdb.XRevRangeN(ctx, Stream, "+", "-", 50).Result()
	if err != nil && err != redis.Nil {
		b.log.Error("stream replay failed", "err", err)
	}
	for i := len(recent) - 1; i >= 0; i-- {
		msg := recent[i]
		lastID = msg.ID
		b.dispatchPayload(hub, msg.Values)
	}
	b.log.Info("subscribed to matchmaking stream", "from", lastID)

	for {
		if err := ctx.Err(); err != nil {
			return
		}
		streams, err := b.rdb.XRead(ctx, &redis.XReadArgs{
			Streams: []string{Stream, lastID},
			Block:   5 * time.Second,
			Count:   50,
		}).Result()
		if err == redis.Nil {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			b.log.Error("stream read failed", "err", err)
			time.Sleep(500 * time.Millisecond)
			continue
		}
		for _, stream := range streams {
			for _, msg := range stream.Messages {
				lastID = msg.ID
				b.dispatchPayload(hub, msg.Values)
			}
		}
	}
}

func (b *Bus) RelayOutbox(ctx context.Context, repo *repository.MatchRepo) {
	if b == nil || repo == nil {
		return
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rows, err := repo.ListUnpublished(ctx, 50)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				b.log.Error("list outbox", "err", err)
				continue
			}
			for _, row := range rows {
				var ev Event
				if err := json.Unmarshal(row.Payload, &ev); err != nil {
					b.log.Error("invalid outbox payload", "id", row.ID, "err", err)
					_ = repo.MarkPublished(ctx, row.ID)
					continue
				}
				if ev.EventID == "" {
					ev.EventID = row.EventID.String()
				}
				if ev.Type == "" {
					ev.Type = row.Type
				}
				if err := b.Publish(ctx, ev); err != nil {
					b.log.Error("outbox xadd", "id", row.ID, "err", err)
					continue
				}
				if err := repo.MarkPublished(ctx, row.ID); err != nil {
					b.log.Error("outbox mark", "id", row.ID, "err", err)
				}
			}
		}
	}
}

func (b *Bus) dispatchPayload(hub *Hub, values map[string]interface{}) {
	raw, _ := values["payload"].(string)
	if raw == "" {
		return
	}
	var ev Event
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		b.log.Error("invalid stream payload", "err", err)
		return
	}
	hub.Dispatch(ev)
}

func (b *Bus) SetPresence(ctx context.Context, playerID string, ttlSeconds int) {
	if b == nil || b.rdb == nil || playerID == "" {
		return
	}
	_ = b.rdb.Set(ctx, "ws_session:"+playerID, "1", 0).Err()
	if ttlSeconds > 0 {
		_ = b.rdb.Expire(ctx, "ws_session:"+playerID, time.Duration(ttlSeconds)*time.Second).Err()
	}
}

func (b *Bus) ClearPresence(ctx context.Context, playerID string) {
	if b == nil || b.rdb == nil || playerID == "" {
		return
	}
	_ = b.rdb.Del(ctx, "ws_session:"+playerID).Err()
}
