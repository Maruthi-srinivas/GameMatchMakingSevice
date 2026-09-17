package obs

import (
	"context"
	"time"
)

type QueueRef struct {
	Mode   string
	Region string
}

type QueueStats interface {
	QueueSize(ctx context.Context, mode, region string) (int64, error)
	ClaimedCount(ctx context.Context) (int64, error)
}

func RunCollector(ctx context.Context, interval time.Duration, fn func(context.Context)) {
	if fn == nil {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		fn(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				fn(ctx)
			}
		}
	}()
}

func SampleQueues(ctx context.Context, q QueueStats, refs []QueueRef) {
	if q == nil {
		return
	}
	for _, ref := range refs {
		n, err := q.QueueSize(ctx, ref.Mode, ref.Region)
		if err != nil {
			continue
		}
		QueueDepth.WithLabelValues(ref.Mode, ref.Region).Set(float64(n))
	}
	if n, err := q.ClaimedCount(ctx); err == nil {
		ClaimedLeases.Set(float64(n))
	}
}
