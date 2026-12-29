//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/database/factories"
	"app/internal/tracking/pipeline"
	"app/internal/tracking/protocol"
	"app/models"
	"app/repositories"
)

func TestPositionBatchRepo_IdempotentAndMonotonic(t *testing.T) {
	ctx := context.Background()
	db := openTestSQL(t)

	orgs := repositories.NewOrganizationRepo(db)
	org := &models.Organization{Name: "Pipe Org", Slug: "pipe-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, org))
	dev, err := factories.CreateDevice(ctx, db, org.ID)
	require.NoError(t, err)

	batchRepo := repositories.NewPositionBatchRepo(db)
	t1 := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
	t2 := t1.Add(time.Minute)

	// Insert t2 first, then duplicate t2 + older out-of-order t1.
	ids, dedup, err := batchRepo.WriteBatch(ctx, []pipeline.EnrichedPosition{
		{
			OrganizationID: org.ID, DeviceID: dev.ID, Protocol: "gt06",
			ServerTime: t2, DeviceTime: t2, FixTime: t2, Valid: true,
			Latitude: 13.0827, Longitude: 80.2707, SpeedKPH: 40, Course: 90,
			Attributes: map[string]any{"totalDistance": 500.0},
		},
	})
	require.NoError(t, err)
	assert.Len(t, ids, 1)
	assert.Zero(t, dedup)

	ids2, dedup2, err := batchRepo.WriteBatch(ctx, []pipeline.EnrichedPosition{
		{
			OrganizationID: org.ID, DeviceID: dev.ID, Protocol: "gt06",
			ServerTime: t2, DeviceTime: t2, FixTime: t2, Valid: true,
			Latitude: 13.0827, Longitude: 80.2707, SpeedKPH: 40, Course: 90,
			Attributes: map[string]any{"totalDistance": 500.0},
		},
		{
			OrganizationID: org.ID, DeviceID: dev.ID, Protocol: "gt06",
			ServerTime: t1, DeviceTime: t1, FixTime: t1, Valid: true,
			Latitude: 13.0800, Longitude: 80.2700, SpeedKPH: 20, Course: 45,
			OutOfOrder: true, Attributes: map[string]any{"outOfOrder": true},
		},
	})
	require.NoError(t, err)
	assert.Len(t, ids2, 1)
	assert.Equal(t, int64(1), dedup2)

	// device_latest_positions must still hold t2 (monotonic guard).
	var latestFix time.Time
	require.NoError(t, db.QueryRowContext(ctx, `SELECT fix_time FROM device_latest_positions WHERE device_id = $1`, dev.ID).Scan(&latestFix))
	assert.True(t, latestFix.UTC().Equal(t2))

	// Hydrate state matches latest snapshot.
	st, ok, err := batchRepo.HydrateDeviceState(ctx, org.ID, dev.ID)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, 500.0, st.TotalDistanceM)
}

func TestGeofenceEvalRepo_CircleAndRecursiveGroupInheritance(t *testing.T) {
	ctx := context.Background()
	db := openTestSQL(t)

	orgs := repositories.NewOrganizationRepo(db)
	org := &models.Organization{Name: "GF Org", Slug: "gf-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, org))

	groups := repositories.NewGroupRepo(db)
	parent := &models.Group{OrganizationID: org.ID, Name: "Parent"}
	require.NoError(t, groups.Create(ctx, parent))
	child := &models.Group{OrganizationID: org.ID, ParentID: &parent.ID, Name: "Child"}
	require.NoError(t, groups.Create(ctx, child))

	dev, err := factories.CreateDevice(ctx, db, org.ID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE devices SET group_id = $1 WHERE id = $2`, child.ID, dev.ID)
	require.NoError(t, err)

	var gfID uuid.UUID
	radius := 500.0
	err = db.QueryRowContext(ctx, `
		INSERT INTO geofences (organization_id, name, area_type, geom, radius_m, attributes)
		VALUES ($1, 'Depot', 'circle', ST_SetSRID(ST_MakePoint(80.2707, 13.0827), 4326), $2, '{}'::jsonb)
		RETURNING id
	`, org.ID, radius).Scan(&gfID)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `INSERT INTO group_geofences (organization_id, group_id, geofence_id) VALUES ($1, $2, $3)`, org.ID, parent.ID, gfID)
	require.NoError(t, err)

	eval := repositories.NewGeofenceEvalRepo(db, time.Minute)
	now := time.Now().UTC()

	// Inside circle -> enter
	changes, err := eval.Evaluate(ctx, pipeline.EnrichedPosition{
		OrganizationID: org.ID, DeviceID: dev.ID, FixTime: now, Valid: true, Latitude: 13.0827, Longitude: 80.2707,
	})
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.True(t, changes[0].Inside)

	// Move outside -> exit
	changes, err = eval.Evaluate(ctx, pipeline.EnrichedPosition{
		OrganizationID: org.ID, DeviceID: dev.ID, FixTime: now.Add(time.Minute), Valid: true, Latitude: 13.2000, Longitude: 80.4000,
	})
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.False(t, changes[0].Inside)
}

func TestRedisStreamSink_ConsumerRoundTrip(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rdb := redis.NewClient(&redis.Options{Addr: os.Getenv("TEST_REDIS_ADDR")})
	defer rdb.Close()

	streamKey := "test:positions:raw:" + uuid.NewString()[:8]
	group := "test-group"
	sink := pipeline.NewRedisStreamSink(rdb, streamKey, 128)
	require.NoError(t, sink.Enqueue(ctx, protocol.RawPosition{
		OrganizationID: uuid.New(),
		DeviceID:       uuid.New(),
		Protocol:       "osmand",
		FixTime:        time.Now().UTC(),
		Valid:          true,
		Latitude:       13.0827,
		Longitude:      80.2707,
		Attributes:     map[string]any{},
	}))

	runner := pipeline.NewRunner(pipeline.RunnerConfig{Workers: 1, QueueSize: 64, BatchSize: 1, BatchMaxWait: 20 * time.Millisecond}, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	runner.Start(ctx)
	consumer := pipeline.NewStreamConsumer(rdb, streamKey, group, "c1", 500*time.Millisecond, runner, nil)
	require.NoError(t, consumer.Start(ctx))

	require.Eventually(t, func() bool { return runner.Metrics().Snapshot(0, 64).PersistedTotal >= 1 }, 3*time.Second, 25*time.Millisecond)
	cancel()
	consumer.Stop()
	_ = runner.Close(context.Background())
	_ = rdb.Del(context.Background(), streamKey)

	// Verify envelope JSON shape
	b, _ := json.Marshal(pipeline.RawMessageEnvelope{})
	assert.Contains(t, string(b), "position")
}
