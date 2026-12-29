//go:build integration

package integration_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/database/factories"
	"app/internal/tracking/protocol"
	"app/internal/tracking/session"
	"app/models"
	"app/repositories"
)

func TestCachedDeviceResolver_AndPubSubInvalidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db := openTestSQL(t)
	rdb := redis.NewClient(&redis.Options{Addr: os.Getenv("TEST_REDIS_ADDR")})
	defer rdb.Close()

	orgs := repositories.NewOrganizationRepo(db)
	org := &models.Organization{Name: "Ingest Org", Slug: "ingest-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, org))
	dev, err := factories.CreateDevice(ctx, db, org.ID)
	require.NoError(t, err)

	resolver := session.NewCachedDeviceResolver(repositories.NewDeviceResolverRepo(db), rdb, nil, time.Minute, time.Minute)
	resolver.StartInvalidationSubscriber(ctx)

	got, err := resolver.Resolve(ctx, dev.UniqueID)
	require.NoError(t, err)
	assert.Equal(t, dev.ID, got.ID)

	// Disable in DB and broadcast invalidation.
	_, err = db.ExecContext(ctx, `UPDATE devices SET disabled_at = NOW() WHERE id = $1`, dev.ID)
	require.NoError(t, err)
	session.PublishDeviceInvalidation(ctx, rdb, dev.UniqueID)

	time.Sleep(150 * time.Millisecond)
	_, err = resolver.Resolve(ctx, dev.UniqueID)
	assert.ErrorIs(t, err, protocol.ErrDeviceDisabled)
}
