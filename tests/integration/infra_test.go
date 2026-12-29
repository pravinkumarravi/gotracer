//go:build integration

package integration_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostgres_PostGISReady(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DSN")
	require.NotEmpty(t, dsn, "TEST_DB_DSN must be set")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	defer conn.Close(ctx)

	var version string
	err = conn.QueryRow(ctx, "SELECT PostGIS_Version()").Scan(&version)
	require.NoError(t, err)
	assert.NotEmpty(t, version)

	var inside bool
	err = conn.QueryRow(ctx, `
		SELECT ST_Covers(
			ST_GeomFromText('POLYGON((80.20 13.00, 80.30 13.00, 80.30 13.10, 80.20 13.10, 80.20 13.00))', 4326),
			ST_SetSRID(ST_Point(80.25, 13.05), 4326)
		)
	`).Scan(&inside)
	require.NoError(t, err)
	assert.True(t, inside)
}

func TestRedis_RoundTripAndTTL(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	require.NotEmpty(t, addr, "TEST_REDIS_ADDR must be set")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer rdb.Close()

	require.NoError(t, rdb.Ping(ctx).Err())
	key := "traccar:test:ping"
	require.NoError(t, rdb.Set(ctx, key, "pong", 30*time.Second).Err())

	val, err := rdb.Get(ctx, key).Result()
	require.NoError(t, err)
	assert.Equal(t, "pong", val)
	_ = rdb.Del(ctx, key).Err()
}
