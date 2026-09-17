package notification

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func TestStreamPublishRoundTrip(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: 14})
	t.Cleanup(func() { _ = rdb.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("redis unavailable: %v", err)
	}

	stream := "test:matchmaking:events:" + uuid.NewString()
	ev := Event{EventID: uuid.NewString(), Type: TypeServerReady, MatchID: uuid.NewString(), PlayerIDs: []string{uuid.NewString()}}
	payload, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	id, err := rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: stream,
		Values: map[string]any{"payload": string(payload)},
	}).Result()
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := rdb.XRange(ctx, stream, id, id).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("got %d messages", len(msgs))
	}
	raw, _ := msgs[0].Values["payload"].(string)
	var got Event
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != TypeServerReady || got.EventID != ev.EventID {
		t.Fatalf("got %+v", got)
	}
}
