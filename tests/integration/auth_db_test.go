//go:build integration

package integration_test

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/auth"
	"app/models"
	"app/repositories"
)

func openTestSQL(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	require.NotEmpty(t, dsn, "TEST_DB_DSN must be set")

	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestAuthRepos_GroupCyclesAndAccessibleTree(t *testing.T) {
	ctx := context.Background()
	db := openTestSQL(t)
	orgs := repositories.NewOrganizationRepo(db)
	users := repositories.NewUserRepo(db)
	groups := repositories.NewGroupRepo(db)

	orgA := &models.Organization{Name: "Org A", Slug: "org-a-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, orgA))

	hash, err := auth.HashPassword("StrongPassword123!")
	require.NoError(t, err)
	u := &models.User{OrganizationID: orgA.ID, Name: "Viewer", Email: "viewer-" + orgA.Slug + "@example.com", PasswordHash: hash, Role: "viewer"}
	require.NoError(t, users.Create(ctx, u))

	root := &models.Group{OrganizationID: orgA.ID, Name: "Root"}
	require.NoError(t, groups.Create(ctx, root))
	child := &models.Group{OrganizationID: orgA.ID, ParentID: &root.ID, Name: "Child"}
	require.NoError(t, groups.Create(ctx, child))
	grand := &models.Group{OrganizationID: orgA.ID, ParentID: &child.ID, Name: "Grandchild"}
	require.NoError(t, groups.Create(ctx, grand))

	cycle, err := groups.WouldCreateCycle(ctx, orgA.ID, root.ID, grand.ID)
	require.NoError(t, err)
	assert.True(t, cycle)

	_, err = db.ExecContext(ctx, `INSERT INTO group_memberships (organization_id, user_id, group_id) VALUES ($1, $2, $3)`, orgA.ID, u.ID, root.ID)
	require.NoError(t, err)

	ids, err := groups.GetAccessibleGroupIDs(ctx, orgA.ID, u.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []any{root.ID, child.ID, grand.ID}, []any{ids[0], ids[1], ids[2]})
}

func TestPasswordReset_SingleUseUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	db := openTestSQL(t)
	orgs := repositories.NewOrganizationRepo(db)
	users := repositories.NewUserRepo(db)
	resets := repositories.NewPasswordResetRepo(db)

	org := &models.Organization{Name: "Reset Org", Slug: "reset-org-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, org))
	hash, err := auth.HashPassword("StrongPassword123!")
	require.NoError(t, err)
	u := &models.User{OrganizationID: org.ID, Name: "User", Email: "reset-" + org.Slug + "@example.com", PasswordHash: hash, Role: "owner"}
	require.NoError(t, users.Create(ctx, u))

	_, tokenHash, err := auth.GenerateResetToken()
	require.NoError(t, err)
	require.NoError(t, resets.Create(ctx, u.ID, tokenHash, time.Now().Add(time.Hour), "127.0.0.1"))

	var okCount atomic.Int32
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, consumeErr := resets.ConsumeByHash(ctx, tokenHash); consumeErr == nil {
				okCount.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(1), okCount.Load())
}

func TestRedisRateLimiter_EnforcesAndClears(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	require.NotEmpty(t, addr, "TEST_REDIS_ADDR must be set")

	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer rdb.Close()

	lim := auth.NewRateLimiter(rdb)
	ctx := context.Background()
	key := auth.LoginAccountKey("alice@example.com", "127.0.0.1")
	_ = lim.Clear(ctx, key)
	t.Cleanup(func() { _ = lim.Clear(ctx, key) })

	for range 3 {
		res, err := lim.Allow(ctx, key, 3, 30*time.Second)
		require.NoError(t, err)
		assert.True(t, res.Allowed)
	}

	blocked, err := lim.Allow(ctx, key, 3, 30*time.Second)
	require.NoError(t, err)
	assert.False(t, blocked.Allowed)
	assert.Greater(t, blocked.RetryAfter, time.Duration(0))

	require.NoError(t, lim.Clear(ctx, key))
	reset, err := lim.Allow(ctx, key, 3, 30*time.Second)
	require.NoError(t, err)
	assert.True(t, reset.Allowed)
}
