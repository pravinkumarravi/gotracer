package config_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/config"
)

func mapLookup(values map[string]string) config.LookupFunc {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func TestLoadFrom_DefaultsValid(t *testing.T) {
	cfg, err := config.LoadFrom(mapLookup(map[string]string{
		"APP_ENV": "local",
	}))
	require.NoError(t, err)
	assert.Equal(t, "Traccar Go", cfg.AppName)
	assert.Equal(t, "all", cfg.Role)
	assert.Equal(t, 15*time.Second, cfg.ShutdownTimeout)
	assert.Equal(t, 1025, cfg.MailPort)
	assert.Equal(t, 12, cfg.PasswordMinLength)
	assert.Equal(t, "block_with_timeout", cfg.IngestQueuePolicy)
	assert.Equal(t, []string{"osmand", "gt06", "teltonika", "h02", "h02-udp"}, cfg.IngestProtocols)
	assert.False(t, cfg.OsmAndRequireSecret)
	assert.Equal(t, time.Duration(0), cfg.GT06TZOffset)
	assert.True(t, cfg.H02AckEnabled)
	assert.Equal(t, 4, cfg.PipelineWorkers)
	assert.Equal(t, 100, cfg.PipelineBatchSize)
	assert.Equal(t, "traccar:positions:raw", cfg.PipelineStreamKey)
	assert.Equal(t, 300, cfg.AlertsDefaultCooldownSeconds)
	assert.Equal(t, 5*time.Minute, cfg.AlertsOfflineTimeout)
	assert.Contains(t, cfg.DatabaseURL, "timezone=UTC")
}

func TestValidate_ProductionAndSafetyGuards(t *testing.T) {
	base := func() *config.Config {
		cfg, err := config.LoadFrom(mapLookup(map[string]string{"APP_ENV": "local"}))
		require.NoError(t, err)
		cfg.SessionSecureCookie = true
		return cfg
	}

	tests := []struct {
		name    string
		mutate  func(*config.Config)
		wantErr string
	}{
		{name: "rejects debug true in production", mutate: func(c *config.Config) { c.Env = "production"; c.Debug = true }, wantErr: "APP_DEBUG must be false"},
		{name: "rejects empty db password in production", mutate: func(c *config.Config) {
			c.Env = "production"
			c.Debug = false
			c.DatabaseURL = "postgres://traccar@127.0.0.1:5432/traccar_go"
		}, wantErr: "DATABASE_URL password is required"},
		{name: "rejects insecure session cookie in production", mutate: func(c *config.Config) { c.Env = "production"; c.Debug = false; c.SessionSecureCookie = false }, wantErr: "SESSION_SECURE_COOKIE must be true"},
		{name: "rejects invalid role", mutate: func(c *config.Config) { c.Role = "invalid" }, wantErr: "invalid APP_ROLE"},
		{name: "rejects non-postgres database url", mutate: func(c *config.Config) { c.DatabaseURL = "sqlite:storage/app.sqlite" }, wantErr: "invalid DATABASE_URL"},
		{name: "rejects invalid queue policy", mutate: func(c *config.Config) { c.IngestQueuePolicy = "explode" }, wantErr: "INGEST_QUEUE_POLICY"},
		{name: "rejects frame timeout greater than read timeout", mutate: func(c *config.Config) { c.IngestReadTimeout = 5 * time.Second; c.IngestFrameTimeout = 10 * time.Second }, wantErr: "INGEST_FRAME_TIMEOUT"},
		{name: "rejects max conns per IP above global max", mutate: func(c *config.Config) { c.IngestMaxConnections = 10; c.IngestMaxConnsPerIP = 20 }, wantErr: "INGEST_MAX_CONNS_PER_IP"},
		{name: "rejects invalid trusted proxy cidr", mutate: func(c *config.Config) { c.IngestTrustedProxies = []string{"not-a-cidr"} }, wantErr: "INGEST_TRUSTED_PROXIES"},
		{name: "rejects invalid udp workers", mutate: func(c *config.Config) { c.IngestUDPWorkers = 0 }, wantErr: "INGEST_UDP_WORKERS"},
		{name: "rejects ingest port collision", mutate: func(c *config.Config) { c.IngestEnabled = true; c.GT06Port = 5055; c.OsmAndPort = 5055 }, wantErr: "port collision"},
		{name: "rejects short osmand secret when required", mutate: func(c *config.Config) { c.OsmAndRequireSecret = true; c.OsmAndSharedSecret = "short" }, wantErr: "OSMAND_SHARED_SECRET"},
		{name: "rejects out-of-range gt06 tz offset", mutate: func(c *config.Config) { c.GT06TZOffset = 15 * time.Hour }, wantErr: "GT06_TZ_OFFSET"},
		{name: "rejects negative out-of-range gt06 tz offset", mutate: func(c *config.Config) { c.GT06TZOffset = -13 * time.Hour }, wantErr: "GT06_TZ_OFFSET"},
		{name: "rejects invalid pipeline workers", mutate: func(c *config.Config) { c.PipelineWorkers = 0 }, wantErr: "PIPELINE_WORKERS"},
		{name: "rejects invalid pipeline batch size", mutate: func(c *config.Config) { c.PipelineBatchSize = 9999 }, wantErr: "PIPELINE_BATCH_SIZE"},
		{name: "rejects invalid geocoder geohash precision", mutate: func(c *config.Config) {
			c.GeocoderEnabled = true
			c.GeocoderURL = "https://nominatim.example/reverse"
			c.GeocoderGeohashPrecision = 12
		}, wantErr: "GEOCODER_GEOHASH_PRECISION"},
		{name: "rejects negative positions retention", mutate: func(c *config.Config) { c.PositionsRetentionDays = -1 }, wantErr: "POSITIONS_RETENTION_DAYS"},
		{name: "rejects invalid webhook private cidr", mutate: func(c *config.Config) { c.WebhookAllowPrivateCIDRs = []string{"bad-cidr"} }, wantErr: "WEBHOOK_ALLOW_PRIVATE_CIDRS"},
		{name: "rejects invalid alerts workers", mutate: func(c *config.Config) { c.AlertsWorkers = 0 }, wantErr: "ALERTS_WORKERS"},
		{name: "rejects invalid alerts cooldown", mutate: func(c *config.Config) { c.AlertsDefaultCooldownSeconds = -1 }, wantErr: "ALERTS_DEFAULT_COOLDOWN_SECONDS"},
		{name: "rejects password min length below 8", mutate: func(c *config.Config) { c.PasswordMinLength = 6 }, wantErr: "AUTH_PASSWORD_MIN_LENGTH"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			tc.mutate(cfg)
			err := cfg.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}
