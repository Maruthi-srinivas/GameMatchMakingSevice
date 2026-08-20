package notification

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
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
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return b.rdb.Publish(ctx, Channel, payload).Err()
}

func (b *Bus) Subscribe(ctx context.Context, hub *Hub) {
	sub := b.rdb.Subscribe(ctx, Channel)
	defer sub.Close()
	ch := sub.Channel()
	b.log.Info("subscribed to matchmaking events")
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			var ev Event
			if err := json.Unmarshal([]byte(msg.Payload), &ev); err != nil {
				b.log.Error("invalid event payload", "err", err)
				continue
			}
			hub.Dispatch(ev)
		}
	}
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
