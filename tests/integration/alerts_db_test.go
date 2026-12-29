//go:build integration

package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/database/factories"
	"app/internal/tracking/alerts"
	"app/internal/tracking/pipeline"
	"app/models"
	"app/policies"
	"app/repositories"
)

func TestAlertsRepo_RulesEventsAndBulkAck(t *testing.T) {
	ctx := context.Background()
	db := openTestSQL(t)

	orgs := repositories.NewOrganizationRepo(db)
	org := &models.Organization{Name: "Alert Org", Slug: "alert-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, org))
	dev, err := factories.CreateDevice(ctx, db, org.ID)
	require.NoError(t, err)
	owner := &models.User{OrganizationID: org.ID, Name: "Owner", Email: "owner-" + time.Now().Format("150405.000") + "@example.com", Role: "owner"}
	require.NoError(t, repositories.NewUserRepo(db).Create(ctx, owner))

	repo := repositories.NewAlertsRepo(db, &alerts.SecretBox{})
	rule := &models.NotificationRule{
		OrganizationID:  org.ID,
		Name:            "SOS Web",
		Type:            "alarm",
		Enabled:         true,
		CooldownSeconds: 300,
	}
	require.NoError(t, repo.CreateRule(ctx, rule, ""))

	id1, inserted, err := repo.InsertEvent(ctx, pipeline.TransitionEvent{
		OrganizationID: org.ID, DeviceID: dev.ID, PositionID: 101, Type: "alarm", EventTime: time.Now().UTC(),
	})
	require.NoError(t, err)
	assert.True(t, inserted)

	// Duplicate position_id suppressed
	_, inserted2, err := repo.InsertEvent(ctx, pipeline.TransitionEvent{
		OrganizationID: org.ID, DeviceID: dev.ID, PositionID: 101, Type: "alarm", EventTime: time.Now().UTC(),
	})
	require.NoError(t, err)
	assert.False(t, inserted2)

	count, err := repo.AcknowledgeBulk(ctx, policies.Principal{UserID: owner.ID, OrgID: org.ID, Role: policies.RoleOwner}, []int64{id1})
	require.NoError(t, err)
	assert.Equal(t, int64(1), count)
}
