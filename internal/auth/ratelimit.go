package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

var rateLimitScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
    redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
local ttl = redis.call("PTTL", KEYS[1])
return {current, ttl}
`)

// RateLimitResult captures the outcome of a single rate-limit check.
type RateLimitResult struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

// RateLimiter enforces fixed-window counters in Redis without storing raw emails.
type RateLimiter struct {
	client redis.UniversalClient
}

// NewRateLimiter constructs a Redis-backed RateLimiter.
func NewRateLimiter(client redis.UniversalClient) *RateLimiter {
	return &RateLimiter{client: client}
}

// LoginAccountKey hashes email + client IP so raw emails are never persisted in Redis keys.
func LoginAccountKey(email, clientIP string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email)) + "|" + strings.TrimSpace(clientIP)))
	return "rl:login:" + hex.EncodeToString(sum[:])
}

// LoginIPKey returns the per-IP ceiling bucket key used against password spraying.
func LoginIPKey(clientIP string) string {
	return "rl:login:ip:" + strings.TrimSpace(clientIP)
}

// Allow increments key within window and reports whether count <= limit.
func (l *RateLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (RateLimitResult, error) {
	if limit < 1 {
		return RateLimitResult{Allowed: false, RetryAfter: window}, nil
	}
	res, err := rateLimitScript.Run(ctx, l.client, []string{key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return RateLimitResult{}, fmt.Errorf("rate limit check: %w", err)
	}
	if len(res) != 2 {
		return RateLimitResult{}, fmt.Errorf("rate limit script returned unexpected length %d", len(res))
	}

	count := int(res[0])
	ttlMS := res[1]
	if ttlMS < 0 {
		ttlMS = window.Milliseconds()
	}

	remaining := max(limit-count, 0)
	return RateLimitResult{
		Allowed:    count <= limit,
		Remaining:  remaining,
		RetryAfter: time.Duration(ttlMS) * time.Millisecond,
	}, nil
}

// Clear deletes a rate-limit bucket (e.g., on successful login).
func (l *RateLimiter) Clear(ctx context.Context, key string) error {
	if err := l.client.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("clear rate limit key: %w", err)
	}
	return nil
}
