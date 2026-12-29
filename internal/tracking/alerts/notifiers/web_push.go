package notifiers

import (
	"context"
	"encoding/json"

	"github.com/redis/go-redis/v9"
)

// WebPushNotifier publishes alert payloads to Redis Pub/Sub (traccar:events:live) for Step 08 live UI updates.
type WebPushNotifier struct {
	rdb     redis.UniversalClient
	channel string
}

func NewWebPushNotifier(rdb redis.UniversalClient, channel string) *WebPushNotifier {
	if channel == "" {
		channel = "traccar:events:live"
	}
	return &WebPushNotifier{rdb: rdb, channel: channel}
}

func (n *WebPushNotifier) Channel() string { return "web" }

func (n *WebPushNotifier) Send(ctx context.Context, payload AlertPayload) Result {
	if n.rdb == nil {
		return Result{}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return Result{Err: err}
	}
	if err := n.rdb.Publish(ctx, n.channel, b).Err(); err != nil {
		return Result{Err: err}
	}
	return Result{}
}
