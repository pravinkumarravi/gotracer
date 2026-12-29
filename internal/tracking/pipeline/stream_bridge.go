package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"app/internal/tracking/protocol"
)

// TransitionSink receives emitted state/geofence transitions (Step 07 consumes traccar:events:pending).
type TransitionSink interface {
	Emit(ctx context.Context, event TransitionEvent) error
}

// LivePublisher fans out persisted positions to Redis Pub/Sub (Step 08 consumes traccar:positions:live).
type LivePublisher interface {
	PublishPosition(ctx context.Context, pos EnrichedPosition) error
}

// RedisTransitionSink writes TransitionEvent payloads to a Redis Stream.
type RedisTransitionSink struct {
	rdb       redis.UniversalClient
	streamKey string
	maxLen    int64
}

func NewRedisTransitionSink(rdb redis.UniversalClient, streamKey string, maxLen int64) *RedisTransitionSink {
	if maxLen <= 0 {
		maxLen = 100000
	}
	return &RedisTransitionSink{rdb: rdb, streamKey: streamKey, maxLen: maxLen}
}

func (s *RedisTransitionSink) Emit(ctx context.Context, event TransitionEvent) error {
	if s.rdb == nil || s.streamKey == "" {
		return nil
	}
	b, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return s.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: s.streamKey,
		MaxLen: s.maxLen,
		Approx: true,
		Values: map[string]any{"payload": string(b)},
	}).Err()
}

// RedisLivePublisher publishes persisted positions to Redis Pub/Sub.
type RedisLivePublisher struct {
	rdb     redis.UniversalClient
	channel string
}

func NewRedisLivePublisher(rdb redis.UniversalClient, channel string) *RedisLivePublisher {
	return &RedisLivePublisher{rdb: rdb, channel: channel}
}

func (p *RedisLivePublisher) PublishPosition(ctx context.Context, pos EnrichedPosition) error {
	if p.rdb == nil || p.channel == "" {
		return nil
	}
	b, err := json.Marshal(pos)
	if err != nil {
		return err
	}
	return p.rdb.Publish(ctx, p.channel, b).Err()
}

// RedisStreamSink implements server.PositionSink by appending decoded RawPosition envelopes to a Redis Stream
// for split multi-node ingest -> worker deployments (APP_ROLE=ingest).
type RedisStreamSink struct {
	rdb       redis.UniversalClient
	streamKey string
	capacity  int
	maxLen    int64
}

func NewRedisStreamSink(rdb redis.UniversalClient, streamKey string, capacity int) *RedisStreamSink {
	if capacity <= 0 {
		capacity = 8192
	}
	return &RedisStreamSink{
		rdb:       rdb,
		streamKey: streamKey,
		capacity:  capacity,
		maxLen:    int64(capacity * 16),
	}
}

func (s *RedisStreamSink) Enqueue(ctx context.Context, pos protocol.RawPosition) error {
	if s.rdb == nil {
		return errors.New("redis client not configured for stream sink")
	}
	b, err := json.Marshal(RawMessageEnvelope{Position: pos})
	if err != nil {
		return err
	}
	return s.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: s.streamKey,
		MaxLen: s.maxLen,
		Approx: true,
		Values: map[string]any{"payload": string(b)},
	}).Err()
}

func (s *RedisStreamSink) Depth() int {
	if s.rdb == nil {
		return 0
	}
	n, err := s.rdb.XLen(context.Background(), s.streamKey).Result()
	if err != nil {
		return 0
	}
	return int(n)
}

func (s *RedisStreamSink) Capacity() int                 { return s.capacity }
func (s *RedisStreamSink) Close(_ context.Context) error { return nil }

// StreamConsumer reads raw positions from a Redis Stream consumer group, handles XAUTOCLAIM recovery,
// forwards to the pipeline Runner, and acknowledges messages with XACK.
type StreamConsumer struct {
	rdb       redis.UniversalClient
	streamKey string
	group     string
	consumer  string
	claimIdle time.Duration
	runner    *Runner
	logger    *slog.Logger

	wg sync.WaitGroup
}

func NewStreamConsumer(rdb redis.UniversalClient, streamKey, group, consumer string, claimIdle time.Duration, runner *Runner, logger *slog.Logger) *StreamConsumer {
	if claimIdle <= 0 {
		claimIdle = 30 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &StreamConsumer{
		rdb:       rdb,
		streamKey: streamKey,
		group:     group,
		consumer:  consumer,
		claimIdle: claimIdle,
		runner:    runner,
		logger:    logger,
	}
}

func (c *StreamConsumer) Start(ctx context.Context) error {
	if c.rdb == nil {
		return errors.New("redis client required for stream consumer")
	}
	err := c.rdb.XGroupCreateMkStream(ctx, c.streamKey, c.group, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return err
	}

	c.wg.Add(2)
	go c.readLoop(ctx)
	go c.claimLoop(ctx)
	return nil
}

func (c *StreamConsumer) Stop() {
	c.wg.Wait()
}

func (c *StreamConsumer) readLoop(ctx context.Context) {
	defer c.wg.Done()
	for {
		if ctx.Err() != nil {
			return
		}
		res, err := c.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    c.group,
			Consumer: c.consumer,
			Streams:  []string{c.streamKey, ">"},
			Count:    64,
			Block:    time.Second,
		}).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) || ctx.Err() != nil {
				continue
			}
			c.logger.Warn("redis stream read error", "stream", c.streamKey, "err", err)
			time.Sleep(250 * time.Millisecond)
			continue
		}
		for _, stream := range res {
			c.processMessages(ctx, stream.Messages)
		}
	}
}

func (c *StreamConsumer) claimLoop(ctx context.Context) {
	defer c.wg.Done()
	ticker := time.NewTicker(c.claimIdle)
	defer ticker.Stop()
	cursor := "0-0"
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			msgs, next, err := c.rdb.XAutoClaim(ctx, &redis.XAutoClaimArgs{
				Stream:   c.streamKey,
				Group:    c.group,
				Consumer: c.consumer,
				MinIdle:  c.claimIdle,
				Start:    cursor,
				Count:    64,
			}).Result()
			if err != nil {
				c.logger.Warn("redis xautoclaim error", "stream", c.streamKey, "err", err)
				continue
			}
			cursor = next
			if len(msgs) > 0 {
				c.processMessages(ctx, msgs)
			}
		}
	}
}

func (c *StreamConsumer) processMessages(ctx context.Context, msgs []redis.XMessage) {
	for _, msg := range msgs {
		raw, ok := msg.Values["payload"].(string)
		if !ok || raw == "" {
			_ = c.rdb.XAck(ctx, c.streamKey, c.group, msg.ID).Err()
			continue
		}
		var env RawMessageEnvelope
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			c.logger.Warn("dropping malformed stream envelope", "msg_id", msg.ID, "err", err)
			_ = c.rdb.XAck(ctx, c.streamKey, c.group, msg.ID).Err()
			continue
		}
		if err := c.runner.Enqueue(ctx, env.Position); err != nil {
			c.logger.Warn("failed to enqueue stream message to pipeline", "msg_id", msg.ID, "err", err)
			continue
		}
		_ = c.rdb.XAck(ctx, c.streamKey, c.group, msg.ID).Err()
	}
}
