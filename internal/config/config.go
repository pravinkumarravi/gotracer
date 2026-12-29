package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// LookupFunc matches os.LookupEnv so callers (such as go.laravel.com config.Env
// or unit tests) can supply environment values without mutating process state.
type LookupFunc func(key string) (string, bool)

// Config holds typed Traccar Go application settings validated at startup.
type Config struct {
	AppName         string
	Env             string
	Debug           bool
	Role            string
	AppURL          string
	ShutdownTimeout time.Duration

	LogLevel  string
	LogFormat string

	DatabaseURL string
	RedisURL    string

	MapStyleURL              string
	GeocoderEnabled          bool
	GeocoderURL              string
	GeocoderUserAgent        string
	GeocoderCacheTTL         time.Duration
	GeocoderRateLimitRPS     float64
	GeocoderQueueSize        int
	GeocoderTimeout          time.Duration
	GeocoderGeohashPrecision int
	GeocoderMinMoveM         float64

	// Position Processing Pipeline (Step 06)
	PipelineEnabled         bool
	PipelineWorkers         int
	PipelineBatchSize       int
	PipelineBatchMaxWait    time.Duration
	PipelineStreamKey       string
	PipelineConsumerGroup   string
	PipelineLiveChannel     string
	PipelineEventsStreamKey string
	PipelineStateCacheTTL   time.Duration
	PipelineClaimIdle       time.Duration

	// Filters & Enrichment (Step 06)
	FilterEnable       bool
	FilterInvalid      bool
	FilterZero         bool
	FilterMaxSpeedKPH  float64
	FilterMaxHDOP      float64
	FilterMaxAccuracyM float64
	FilterDuplicate    bool
	FilterMinDistanceM float64
	FilterMinPeriod    time.Duration
	FilterSkipLimit    time.Duration
	FilterFutureSkew   time.Duration
	FilterMaxJumpSpeed float64
	MotionSpeedKPH     float64
	MotionStopDelay    time.Duration
	HoursMaxGap        time.Duration

	// Geofences & Partition Maintenance (Step 06)
	GeofenceEvalEnabled           bool
	GeofenceEmptyCacheTTL         time.Duration
	PositionsRetentionDays        int
	PositionsPartitionMonthsAhead int

	// Events & Alerting Engine (Step 07)
	AlertsEnabled                bool
	AlertsWorkers                int
	AlertsOfflineSweepInterval   time.Duration
	AlertsOfflineTimeout         time.Duration
	AlertsDefaultCooldownSeconds int
	AlertsWebhookTimeout         time.Duration
	AlertsWebhookMaxRetries      int
	WebhookAllowPrivateCIDRs     []string
	WebhookSecretKey             string
	AlertsLiveChannel            string
	MailFromAddress              string
	MailFromName                 string

	IngestEnabled             bool
	IngestBindAddr            string
	IngestProtocols           []string
	IngestMaxFrameBytes       int
	IngestReadTimeout         time.Duration
	IngestWriteTimeout        time.Duration
	IngestFrameTimeout        time.Duration
	IngestMaxHTTPBodyBytes    int
	IngestMaxConnections      int
	IngestMaxConnsPerIP       int
	IngestConnRatePerSec      float64
	IngestConnRateBurst       int
	IngestUDPWorkers          int
	IngestUDPQueueSize        int
	IngestQueueSize           int
	IngestQueuePolicy         string
	IngestQueueEnqueueTimeout time.Duration
	IngestDeviceCacheTTL      time.Duration
	IngestUnknownCacheTTL     time.Duration
	IngestLogUnknown          bool
	IngestUnknownMaxRows      int
	IngestDrainTimeout        time.Duration
	IngestTrustedProxies      []string
	OsmAndPort                int
	GT06Port                  int
	TeltonikaPort             int
	H02Port                   int
	OsmAndRequireSecret       bool
	OsmAndSharedSecret        string
	GT06TZOffset              time.Duration
	H02AckEnabled             bool

	MailHost           string
	MailPort           int
	MetricsBearerToken string

	// Auth & Sessions (Step 02)
	RegistrationEnabled bool
	SessionCookieName   string
	SessionTTL          time.Duration
	SessionRememberTTL  time.Duration
	SessionSecureCookie bool
	LoginRateLimit      int
	LoginRateWindow     time.Duration
	PasswordMinLength   int
	ResetTokenTTL       time.Duration
	MaxTokensPerUser    int
}

// Load reads settings from the process environment and validates them.
func Load() (*Config, error) {
	return LoadFrom(os.LookupEnv)
}

// LoadFrom reads settings via lookup and validates them.
func LoadFrom(lookup LookupFunc) (*Config, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}

	cfg := &Config{
		AppName:         getEnv(lookup, "APP_NAME", "Traccar Go"),
		Env:             strings.ToLower(getEnv(lookup, "APP_ENV", "local")),
		Debug:           getBool(lookup, "APP_DEBUG", false),
		Role:            strings.ToLower(getEnv(lookup, "APP_ROLE", "all")),
		AppURL:          getEnv(lookup, "APP_URL", "http://localhost:8000"),
		ShutdownTimeout: getDuration(lookup, "APP_SHUTDOWN_TIMEOUT", 15*time.Second),

		LogLevel:  strings.ToLower(getEnv(lookup, "LOG_LEVEL", "info")),
		LogFormat: strings.ToLower(getEnv(lookup, "LOG_FORMAT", "json")),

		DatabaseURL: getEnv(lookup, "DATABASE_URL", "postgres://traccar:secret@127.0.0.1:5432/traccar_go?sslmode=disable&timezone=UTC"),
		RedisURL:    getEnv(lookup, "REDIS_URL", "redis://127.0.0.1:6379"),

		MapStyleURL:              getEnv(lookup, "MAP_STYLE_URL", "https://demotiles.maplibre.org/style.json"),
		GeocoderEnabled:          getBool(lookup, "GEOCODER_ENABLED", false),
		GeocoderURL:              getEnv(lookup, "GEOCODER_URL", ""),
		GeocoderUserAgent:        getEnv(lookup, "GEOCODER_USER_AGENT", "TraccarGo/0.1 (admin@example.com)"),
		GeocoderCacheTTL:         getDuration(lookup, "GEOCODER_CACHE_TTL", 720*time.Hour),
		GeocoderRateLimitRPS:     getFloat(lookup, "GEOCODER_RATE_LIMIT_RPS", 1.0),
		GeocoderQueueSize:        getInt(lookup, "GEOCODER_QUEUE_SIZE", 1024),
		GeocoderTimeout:          getDuration(lookup, "GEOCODER_TIMEOUT", 5*time.Second),
		GeocoderGeohashPrecision: getInt(lookup, "GEOCODER_GEOHASH_PRECISION", 7),
		GeocoderMinMoveM:         getFloat(lookup, "GEOCODER_MIN_MOVE_M", 50.0),

		PipelineEnabled:         getBool(lookup, "PIPELINE_ENABLED", true),
		PipelineWorkers:         getInt(lookup, "PIPELINE_WORKERS", 4),
		PipelineBatchSize:       getInt(lookup, "PIPELINE_BATCH_SIZE", 100),
		PipelineBatchMaxWait:    getDuration(lookup, "PIPELINE_BATCH_MAX_WAIT", 500*time.Millisecond),
		PipelineStreamKey:       getEnv(lookup, "PIPELINE_STREAM_KEY", "traccar:positions:raw"),
		PipelineConsumerGroup:   getEnv(lookup, "PIPELINE_CONSUMER_GROUP", "pipeline-workers"),
		PipelineLiveChannel:     getEnv(lookup, "PIPELINE_LIVE_CHANNEL", "traccar:positions:live"),
		PipelineEventsStreamKey: getEnv(lookup, "PIPELINE_EVENTS_STREAM_KEY", "traccar:events:pending"),
		PipelineStateCacheTTL:   getDuration(lookup, "PIPELINE_STATE_CACHE_TTL", 30*time.Minute),
		PipelineClaimIdle:       getDuration(lookup, "PIPELINE_CLAIM_IDLE", 30*time.Second),

		FilterEnable:       getBool(lookup, "FILTER_ENABLE", true),
		FilterInvalid:      getBool(lookup, "FILTER_INVALID", false),
		FilterZero:         getBool(lookup, "FILTER_ZERO", true),
		FilterMaxSpeedKPH:  getFloat(lookup, "FILTER_MAX_SPEED_KPH", 300.0),
		FilterMaxHDOP:      getFloat(lookup, "FILTER_MAX_HDOP", 10.0),
		FilterMaxAccuracyM: getFloat(lookup, "FILTER_MAX_ACCURACY_M", 500.0),
		FilterDuplicate:    getBool(lookup, "FILTER_DUPLICATE", true),
		FilterMinDistanceM: getFloat(lookup, "FILTER_MIN_DISTANCE_M", 0.0),
		FilterMinPeriod:    getDuration(lookup, "FILTER_MIN_PERIOD", 0),
		FilterSkipLimit:    getDuration(lookup, "FILTER_SKIP_LIMIT", 5*time.Minute),
		FilterFutureSkew:   getDuration(lookup, "FILTER_FUTURE_SKEW", 24*time.Hour),
		FilterMaxJumpSpeed: getFloat(lookup, "FILTER_MAX_JUMP_SPEED_KPH", 400.0),
		MotionSpeedKPH:     getFloat(lookup, "FILTER_MOTION_SPEED_KPH", 2.0),
		MotionStopDelay:    getDuration(lookup, "FILTER_MOTION_STOP_DELAY", 60*time.Second),
		HoursMaxGap:        getDuration(lookup, "FILTER_HOURS_MAX_GAP", 6*time.Hour),

		GeofenceEvalEnabled:           getBool(lookup, "GEOFENCE_EVAL_ENABLED", true),
		GeofenceEmptyCacheTTL:         getDuration(lookup, "GEOFENCE_EMPTY_CACHE_TTL", 2*time.Minute),
		PositionsRetentionDays:        getInt(lookup, "POSITIONS_RETENTION_DAYS", 0),
		PositionsPartitionMonthsAhead: getInt(lookup, "POSITIONS_PARTITION_MONTHS_AHEAD", 3),

		AlertsEnabled:                getBool(lookup, "ALERTS_ENABLED", true),
		AlertsWorkers:                getInt(lookup, "ALERTS_WORKERS", 2),
		AlertsOfflineSweepInterval:   getDuration(lookup, "ALERTS_OFFLINE_SWEEP_INTERVAL", 60*time.Second),
		AlertsOfflineTimeout:         getDuration(lookup, "ALERTS_OFFLINE_TIMEOUT", 5*time.Minute),
		AlertsDefaultCooldownSeconds: getInt(lookup, "ALERTS_DEFAULT_COOLDOWN_SECONDS", 300),
		AlertsWebhookTimeout:         getDuration(lookup, "ALERTS_WEBHOOK_TIMEOUT", 10*time.Second),
		AlertsWebhookMaxRetries:      getInt(lookup, "ALERTS_WEBHOOK_MAX_RETRIES", 3),
		WebhookAllowPrivateCIDRs:     getList(lookup, "WEBHOOK_ALLOW_PRIVATE_CIDRS", nil),
		WebhookSecretKey:             getEnv(lookup, "WEBHOOK_SECRET_KEY", ""),
		AlertsLiveChannel:            getEnv(lookup, "ALERTS_LIVE_CHANNEL", "traccar:events:live"),
		MailFromAddress:              getEnv(lookup, "MAIL_FROM_ADDRESS", "alerts@traccar-go.local"),
		MailFromName:                 getEnv(lookup, "MAIL_FROM_NAME", "Traccar Go"),

		IngestEnabled:             getBool(lookup, "INGEST_ENABLED", false),
		IngestBindAddr:            getEnv(lookup, "INGEST_BIND_ADDR", "0.0.0.0"),
		IngestProtocols:           getList(lookup, "INGEST_PROTOCOLS", []string{"osmand", "gt06", "teltonika", "h02", "h02-udp"}),
		IngestMaxFrameBytes:       getInt(lookup, "INGEST_MAX_FRAME_BYTES", 16384),
		IngestReadTimeout:         getDuration(lookup, "INGEST_READ_TIMEOUT", 5*time.Minute),
		IngestWriteTimeout:        getDuration(lookup, "INGEST_WRITE_TIMEOUT", 10*time.Second),
		IngestFrameTimeout:        getDuration(lookup, "INGEST_FRAME_TIMEOUT", 30*time.Second),
		IngestMaxHTTPBodyBytes:    getInt(lookup, "INGEST_MAX_HTTP_BODY_BYTES", 65536),
		IngestMaxConnections:      getInt(lookup, "INGEST_MAX_CONNECTIONS", 10000),
		IngestMaxConnsPerIP:       getInt(lookup, "INGEST_MAX_CONNS_PER_IP", 200),
		IngestConnRatePerSec:      getFloat(lookup, "INGEST_CONN_RATE_PER_SEC", 50),
		IngestConnRateBurst:       getInt(lookup, "INGEST_CONN_RATE_BURST", 100),
		IngestUDPWorkers:          getInt(lookup, "INGEST_UDP_WORKERS", 4),
		IngestUDPQueueSize:        getInt(lookup, "INGEST_UDP_QUEUE_SIZE", 4096),
		IngestQueueSize:           getInt(lookup, "INGEST_QUEUE_SIZE", 8192),
		IngestQueuePolicy:         strings.ToLower(getEnv(lookup, "INGEST_QUEUE_POLICY", "block_with_timeout")),
		IngestQueueEnqueueTimeout: getDuration(lookup, "INGEST_QUEUE_ENQUEUE_TIMEOUT", 2*time.Second),
		IngestDeviceCacheTTL:      getDuration(lookup, "INGEST_DEVICE_CACHE_TTL", 5*time.Minute),
		IngestUnknownCacheTTL:     getDuration(lookup, "INGEST_UNKNOWN_CACHE_TTL", 60*time.Second),
		IngestLogUnknown:          getBool(lookup, "INGEST_LOG_UNKNOWN", true),
		IngestUnknownMaxRows:      getInt(lookup, "INGEST_UNKNOWN_MAX_ROWS", 5000),
		IngestDrainTimeout:        getDuration(lookup, "INGEST_DRAIN_TIMEOUT", 10*time.Second),
		IngestTrustedProxies:      getList(lookup, "INGEST_TRUSTED_PROXIES", nil),
		OsmAndPort:                getInt(lookup, "INGEST_OSMAND_PORT", 5055),
		GT06Port:                  getInt(lookup, "INGEST_GT06_PORT", 5023),
		TeltonikaPort:             getInt(lookup, "INGEST_TELTONIKA_PORT", 5027),
		H02Port:                   getInt(lookup, "INGEST_H02_PORT", 5013),
		OsmAndRequireSecret:       getBool(lookup, "OSMAND_REQUIRE_SECRET", false),
		OsmAndSharedSecret:        getEnv(lookup, "OSMAND_SHARED_SECRET", ""),
		GT06TZOffset:              getDuration(lookup, "GT06_TZ_OFFSET", 0),
		H02AckEnabled:             getBool(lookup, "H02_ACK_ENABLED", true),

		MailHost:           getEnv(lookup, "MAIL_HOST", "127.0.0.1"),
		MailPort:           getInt(lookup, "MAIL_PORT", 1025),
		MetricsBearerToken: getEnv(lookup, "METRICS_BEARER_TOKEN", ""),

		RegistrationEnabled: getBool(lookup, "AUTH_REGISTRATION_ENABLED", false),
		SessionCookieName:   getEnv(lookup, "SESSION_COOKIE_NAME", "traccar_session"),
		SessionTTL:          getDuration(lookup, "SESSION_TTL", 24*time.Hour),
		SessionRememberTTL:  getDuration(lookup, "SESSION_REMEMBER_TTL", 720*time.Hour),
		SessionSecureCookie: getBool(lookup, "SESSION_SECURE_COOKIE", false),
		LoginRateLimit:      getInt(lookup, "AUTH_LOGIN_RATE_LIMIT", 10),
		LoginRateWindow:     getDuration(lookup, "AUTH_LOGIN_RATE_WINDOW", 15*time.Minute),
		PasswordMinLength:   getInt(lookup, "AUTH_PASSWORD_MIN_LENGTH", 12),
		ResetTokenTTL:       getDuration(lookup, "AUTH_RESET_TOKEN_TTL", time.Hour),
		MaxTokensPerUser:    getInt(lookup, "AUTH_MAX_TOKENS_PER_USER", 20),
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate enforces invariants across environment, database, Redis, ingestion,
// geocoding, mail, and auth settings.
func (c *Config) Validate() error {
	validRoles := []string{"all", "web", "ingest", "worker"}
	if !slices.Contains(validRoles, c.Role) {
		return fmt.Errorf("invalid APP_ROLE %q: must be one of %v", c.Role, validRoles)
	}

	validLogLevels := []string{"debug", "info", "warn", "error"}
	if !slices.Contains(validLogLevels, c.LogLevel) {
		return fmt.Errorf("invalid LOG_LEVEL %q: must be one of %v", c.LogLevel, validLogLevels)
	}

	validLogFormats := []string{"text", "json"}
	if !slices.Contains(validLogFormats, c.LogFormat) {
		return fmt.Errorf("invalid LOG_FORMAT %q: must be one of %v", c.LogFormat, validLogFormats)
	}

	if c.ShutdownTimeout <= 0 {
		return fmt.Errorf("APP_SHUTDOWN_TIMEOUT must be positive, got %s", c.ShutdownTimeout)
	}

	dbURL, err := url.Parse(c.DatabaseURL)
	if err != nil || (dbURL.Scheme != "postgres" && dbURL.Scheme != "postgresql") || dbURL.Host == "" {
		return fmt.Errorf("invalid DATABASE_URL: must be a postgres:// or postgresql:// URL with host")
	}
	if strings.TrimPrefix(dbURL.Path, "/") == "" {
		return fmt.Errorf("invalid DATABASE_URL: database name is required")
	}

	redisURL, err := url.Parse(c.RedisURL)
	if err != nil || (redisURL.Scheme != "redis" && redisURL.Scheme != "rediss") || redisURL.Host == "" {
		return fmt.Errorf("invalid REDIS_URL: must be a redis:// or rediss:// URL with host")
	}

	if c.Env == "production" && c.Debug {
		return fmt.Errorf("APP_DEBUG must be false when APP_ENV=production")
	}
	if c.Env == "production" {
		pw, hasPw := dbURL.User.Password()
		if !hasPw || pw == "" {
			return fmt.Errorf("DATABASE_URL password is required when APP_ENV=production")
		}
		if !c.SessionSecureCookie {
			return fmt.Errorf("SESSION_SECURE_COOKIE must be true when APP_ENV=production")
		}
	}

	if strings.TrimSpace(c.IngestBindAddr) == "" {
		return fmt.Errorf("INGEST_BIND_ADDR must not be empty")
	}
	if c.IngestMaxFrameBytes < 256 || c.IngestMaxFrameBytes > 1048576 {
		return fmt.Errorf("INGEST_MAX_FRAME_BYTES out of safe range (256..1048576): %d", c.IngestMaxFrameBytes)
	}
	if c.IngestReadTimeout <= 0 {
		return fmt.Errorf("INGEST_READ_TIMEOUT must be positive, got %s", c.IngestReadTimeout)
	}
	if c.IngestWriteTimeout <= 0 || c.IngestWriteTimeout > 2*time.Minute {
		return fmt.Errorf("INGEST_WRITE_TIMEOUT out of safe range (0..2m]: %s", c.IngestWriteTimeout)
	}
	if c.IngestFrameTimeout <= 0 || c.IngestFrameTimeout > c.IngestReadTimeout {
		return fmt.Errorf("INGEST_FRAME_TIMEOUT must be > 0 and <= INGEST_READ_TIMEOUT (%s): %s", c.IngestReadTimeout, c.IngestFrameTimeout)
	}
	if c.IngestMaxHTTPBodyBytes < 1024 || c.IngestMaxHTTPBodyBytes > 1048576 {
		return fmt.Errorf("INGEST_MAX_HTTP_BODY_BYTES out of safe range (1024..1048576): %d", c.IngestMaxHTTPBodyBytes)
	}
	if c.IngestMaxConnections < 1 {
		return fmt.Errorf("INGEST_MAX_CONNECTIONS must be positive, got %d", c.IngestMaxConnections)
	}
	if c.IngestMaxConnsPerIP < 1 || c.IngestMaxConnsPerIP > c.IngestMaxConnections {
		return fmt.Errorf("INGEST_MAX_CONNS_PER_IP must be in 1..%d, got %d", c.IngestMaxConnections, c.IngestMaxConnsPerIP)
	}
	if c.IngestConnRatePerSec <= 0 {
		return fmt.Errorf("INGEST_CONN_RATE_PER_SEC must be positive, got %v", c.IngestConnRatePerSec)
	}
	if c.IngestConnRateBurst < 1 {
		return fmt.Errorf("INGEST_CONN_RATE_BURST must be positive, got %d", c.IngestConnRateBurst)
	}
	if c.IngestUDPWorkers < 1 || c.IngestUDPWorkers > 64 {
		return fmt.Errorf("INGEST_UDP_WORKERS out of safe range (1..64): %d", c.IngestUDPWorkers)
	}
	if c.IngestUDPQueueSize < 64 || c.IngestUDPQueueSize > 1000000 {
		return fmt.Errorf("INGEST_UDP_QUEUE_SIZE out of safe range (64..1000000): %d", c.IngestUDPQueueSize)
	}
	if c.IngestQueueSize < 64 || c.IngestQueueSize > 1000000 {
		return fmt.Errorf("INGEST_QUEUE_SIZE out of safe range (64..1000000): %d", c.IngestQueueSize)
	}
	if c.IngestQueuePolicy != "block_with_timeout" && c.IngestQueuePolicy != "drop_newest" {
		return fmt.Errorf("invalid INGEST_QUEUE_POLICY %q: must be block_with_timeout or drop_newest", c.IngestQueuePolicy)
	}
	if c.IngestQueueEnqueueTimeout < 10*time.Millisecond || c.IngestQueueEnqueueTimeout > 30*time.Second {
		return fmt.Errorf("INGEST_QUEUE_ENQUEUE_TIMEOUT out of safe range (10ms..30s): %s", c.IngestQueueEnqueueTimeout)
	}
	if c.IngestDeviceCacheTTL < 5*time.Second || c.IngestDeviceCacheTTL > time.Hour {
		return fmt.Errorf("INGEST_DEVICE_CACHE_TTL out of safe range (5s..1h): %s", c.IngestDeviceCacheTTL)
	}
	if c.IngestUnknownCacheTTL < 5*time.Second || c.IngestUnknownCacheTTL > 15*time.Minute {
		return fmt.Errorf("INGEST_UNKNOWN_CACHE_TTL out of safe range (5s..15m): %s", c.IngestUnknownCacheTTL)
	}
	if c.IngestUnknownMaxRows < 100 || c.IngestUnknownMaxRows > 100000 {
		return fmt.Errorf("INGEST_UNKNOWN_MAX_ROWS out of safe range (100..100000): %d", c.IngestUnknownMaxRows)
	}
	if c.IngestDrainTimeout < time.Second || c.IngestDrainTimeout > 60*time.Second {
		return fmt.Errorf("INGEST_DRAIN_TIMEOUT out of safe range (1s..60s): %s", c.IngestDrainTimeout)
	}
	for _, cidr := range c.IngestTrustedProxies {
		if _, parseErr := netip.ParsePrefix(cidr); parseErr != nil {
			return fmt.Errorf("invalid CIDR in INGEST_TRUSTED_PROXIES %q: %w", cidr, parseErr)
		}
	}

	if c.OsmAndRequireSecret && len(c.OsmAndSharedSecret) < 16 {
		return fmt.Errorf("OSMAND_SHARED_SECRET must be at least 16 characters when OSMAND_REQUIRE_SECRET=true")
	}
	if c.GT06TZOffset < -12*time.Hour || c.GT06TZOffset > 14*time.Hour {
		return fmt.Errorf("GT06_TZ_OFFSET out of range (-12h..+14h): %s", c.GT06TZOffset)
	}

	if c.IngestEnabled {
		ports := map[string]int{
			"INGEST_OSMAND_PORT":    c.OsmAndPort,
			"INGEST_GT06_PORT":      c.GT06Port,
			"INGEST_TELTONIKA_PORT": c.TeltonikaPort,
			"INGEST_H02_PORT":       c.H02Port,
		}
		seen := make(map[int]string, len(ports))
		for name, p := range ports {
			if p < 1 || p > 65535 {
				return fmt.Errorf("invalid %s: %d", name, p)
			}
			if prev, exists := seen[p]; exists {
				return fmt.Errorf("port collision: %s and %s both use %d", prev, name, p)
			}
			seen[p] = name
		}
	}

	if c.GeocoderEnabled {
		u, parseErr := url.Parse(c.GeocoderURL)
		if parseErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("invalid GEOCODER_URL %q", c.GeocoderURL)
		}
		if c.GeocoderRateLimitRPS <= 0 || c.GeocoderRateLimitRPS > 100 {
			return fmt.Errorf("GEOCODER_RATE_LIMIT_RPS out of safe range (0..100]: %v", c.GeocoderRateLimitRPS)
		}
		if c.GeocoderQueueSize < 16 || c.GeocoderQueueSize > 100000 {
			return fmt.Errorf("GEOCODER_QUEUE_SIZE out of safe range (16..100000): %d", c.GeocoderQueueSize)
		}
		if c.GeocoderTimeout < 500*time.Millisecond || c.GeocoderTimeout > 30*time.Second {
			return fmt.Errorf("GEOCODER_TIMEOUT out of safe range (500ms..30s): %s", c.GeocoderTimeout)
		}
		if c.GeocoderGeohashPrecision < 4 || c.GeocoderGeohashPrecision > 9 {
			return fmt.Errorf("GEOCODER_GEOHASH_PRECISION out of safe range (4..9): %d", c.GeocoderGeohashPrecision)
		}
	}

	if c.PipelineWorkers < 1 || c.PipelineWorkers > 64 {
		return fmt.Errorf("PIPELINE_WORKERS out of safe range (1..64): %d", c.PipelineWorkers)
	}
	if c.PipelineBatchSize < 1 || c.PipelineBatchSize > 5000 {
		return fmt.Errorf("PIPELINE_BATCH_SIZE out of safe range (1..5000): %d", c.PipelineBatchSize)
	}
	if c.PipelineBatchMaxWait < 10*time.Millisecond || c.PipelineBatchMaxWait > 30*time.Second {
		return fmt.Errorf("PIPELINE_BATCH_MAX_WAIT out of safe range (10ms..30s): %s", c.PipelineBatchMaxWait)
	}
	if strings.TrimSpace(c.PipelineStreamKey) == "" || strings.TrimSpace(c.PipelineConsumerGroup) == "" {
		return fmt.Errorf("PIPELINE_STREAM_KEY and PIPELINE_CONSUMER_GROUP must not be empty")
	}
	if c.FilterMaxSpeedKPH < 0 || c.FilterMaxJumpSpeed < 0 || c.FilterMaxHDOP < 0 || c.FilterMaxAccuracyM < 0 {
		return fmt.Errorf("FILTER_* numeric thresholds must be non-negative")
	}
	if c.PositionsRetentionDays < 0 || c.PositionsPartitionMonthsAhead < 1 || c.PositionsPartitionMonthsAhead > 24 {
		return fmt.Errorf("POSITIONS_RETENTION_DAYS must be >= 0 and POSITIONS_PARTITION_MONTHS_AHEAD in 1..24")
	}

	if c.AlertsWorkers < 1 || c.AlertsWorkers > 32 {
		return fmt.Errorf("ALERTS_WORKERS out of safe range (1..32): %d", c.AlertsWorkers)
	}
	if c.AlertsOfflineSweepInterval < 5*time.Second || c.AlertsOfflineSweepInterval > time.Hour {
		return fmt.Errorf("ALERTS_OFFLINE_SWEEP_INTERVAL out of safe range (5s..1h): %s", c.AlertsOfflineSweepInterval)
	}
	if c.AlertsOfflineTimeout < 30*time.Second || c.AlertsOfflineTimeout > 24*time.Hour {
		return fmt.Errorf("ALERTS_OFFLINE_TIMEOUT out of safe range (30s..24h): %s", c.AlertsOfflineTimeout)
	}
	if c.AlertsDefaultCooldownSeconds < 0 || c.AlertsDefaultCooldownSeconds > 86400 {
		return fmt.Errorf("ALERTS_DEFAULT_COOLDOWN_SECONDS out of safe range (0..86400): %d", c.AlertsDefaultCooldownSeconds)
	}
	if c.AlertsWebhookTimeout < time.Second || c.AlertsWebhookTimeout > time.Minute {
		return fmt.Errorf("ALERTS_WEBHOOK_TIMEOUT out of safe range (1s..1m): %s", c.AlertsWebhookTimeout)
	}
	if c.AlertsWebhookMaxRetries < 0 || c.AlertsWebhookMaxRetries > 10 {
		return fmt.Errorf("ALERTS_WEBHOOK_MAX_RETRIES out of safe range (0..10): %d", c.AlertsWebhookMaxRetries)
	}
	for _, cidr := range c.WebhookAllowPrivateCIDRs {
		if _, parseErr := netip.ParsePrefix(cidr); parseErr != nil {
			return fmt.Errorf("invalid CIDR in WEBHOOK_ALLOW_PRIVATE_CIDRS %q: %w", cidr, parseErr)
		}
	}

	if c.MailPort < 1 || c.MailPort > 65535 {
		return fmt.Errorf("invalid MAIL_PORT: %d", c.MailPort)
	}

	if c.SessionTTL <= 0 {
		return fmt.Errorf("SESSION_TTL must be positive, got %s", c.SessionTTL)
	}
	if c.SessionRememberTTL <= 0 {
		return fmt.Errorf("SESSION_REMEMBER_TTL must be positive, got %s", c.SessionRememberTTL)
	}
	if c.LoginRateLimit < 1 {
		return fmt.Errorf("AUTH_LOGIN_RATE_LIMIT must be positive, got %d", c.LoginRateLimit)
	}
	if c.LoginRateWindow <= 0 {
		return fmt.Errorf("AUTH_LOGIN_RATE_WINDOW must be positive, got %s", c.LoginRateWindow)
	}
	if c.PasswordMinLength < 8 || c.PasswordMinLength > 128 {
		return fmt.Errorf("AUTH_PASSWORD_MIN_LENGTH out of safe range (8..128): %d", c.PasswordMinLength)
	}
	if c.ResetTokenTTL <= 0 {
		return fmt.Errorf("AUTH_RESET_TOKEN_TTL must be positive, got %s", c.ResetTokenTTL)
	}
	if c.MaxTokensPerUser < 1 || c.MaxTokensPerUser > 200 {
		return fmt.Errorf("AUTH_MAX_TOKENS_PER_USER out of safe range (1..200): %d", c.MaxTokensPerUser)
	}

	return nil
}

func getEnv(lookup LookupFunc, key, fallback string) string {
	if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func getInt(lookup LookupFunc, key string, fallback int) int {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return n
}

func getFloat(lookup LookupFunc, key string, fallback float64) float64 {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return fallback
	}
	return f
}

func getBool(lookup LookupFunc, key string, fallback bool) bool {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return b
}

func getDuration(lookup LookupFunc, key string, fallback time.Duration) time.Duration {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return d
}

func getList(lookup LookupFunc, key string, fallback []string) []string {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		if fallback == nil {
			return []string{}
		}
		out := make([]string, len(fallback))
		copy(out, fallback)
		return out
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.ToLower(strings.TrimSpace(p)); t != "" {
			out = append(out, t)
		}
	}
	return out
}
