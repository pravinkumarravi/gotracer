package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"app/internal/tracking/pipeline"
)

// EventConsumer consumes TransitionEvents from Redis Stream traccar:events:pending
// using a consumer group ("alerts-workers") with XACK after handling.
type EventConsumer struct {
	rdb       redis.UniversalClient
	streamKey string
	group     string
	consumer  string
	engine    *Engine
	logger    *slog.Logger
	wg        sync.WaitGroup
}

func NewEventConsumer(rdb redis.UniversalClient, streamKey, group, consumer string, engine *Engine, logger *slog.Logger) *EventConsumer {
	if group == "" {
		group = "alerts-workers"
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &EventConsumer{
		rdb:       rdb,
		streamKey: streamKey,
		group:     group,
		consumer:  consumer,
		engine:    engine,
		logger:    logger,
	}
}

func (c *EventConsumer) Start(ctx context.Context) error {
	if c.rdb == nil {
		return nil
	}
	if err := c.rdb.XGroupCreateMkStream(ctx, c.streamKey, c.group, "0").Err(); err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return err
	}
	c.wg.Add(1)
	go c.loop(ctx)
	return nil
}

func (c *EventConsumer) Stop() {
	c.wg.Wait()
}

func (c *EventConsumer) loop(ctx context.Context) {
	defer c.wg.Done()
	for {
		if ctx.Err() != nil {
			return
		}
		res, err := c.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    c.group,
			Consumer: c.consumer,
			Streams:  []string{c.streamKey, ">"},
			Count:    32,
			Block:    time.Second,
		}).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) || ctx.Err() != nil {
				continue
			}
			c.logger.Warn("alerts event stream read error", "err", err)
			time.Sleep(250 * time.Millisecond)
			continue
		}
		for _, stream := range res {
			for _, msg := range stream.Messages {
				raw, ok := msg.Values["payload"].(string)
				if !ok || raw == "" {
					_ = c.rdb.XAck(ctx, c.streamKey, c.group, msg.ID).Err()
					continue
				}
				var ev pipeline.TransitionEvent
				if err := json.Unmarshal([]byte(raw), &ev); err != nil {
					_ = c.rdb.XAck(ctx, c.streamKey, c.group, msg.ID).Err()
					continue
				}
				if err := c.engine.HandleEvent(ctx, ev); err != nil {
					c.logger.Warn("alerts handle event failed", "msg_id", msg.ID, "err", err)
					continue
				}
				_ = c.rdb.XAck(ctx, c.streamKey, c.group, msg.ID).Err()
			}
		}
	}
}
