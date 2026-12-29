package commands

import (
	"context"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/redis"

	"app/internal/geo"
	"app/internal/observability"
	"app/internal/tracking/alerts"
	"app/internal/tracking/alerts/notifiers"
	"app/internal/tracking/pipeline"
	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/register"
	"app/internal/tracking/server"
	"app/internal/tracking/session"
	"app/repositories"
	"app/services"
)

// IngestStart launches the embedded TCP/UDP/HTTP GPS ingestion engine and/or
// position processing pipeline depending on APP_ROLE (all|ingest|worker).
type IngestStart struct{}

func (*IngestStart) Name() string        { return "ingest:start" }
func (*IngestStart) Description() string { return "Start the embedded GPS tracker ingestion engine" }

func (*IngestStart) Run(ctx context.Context, c *console.Console) error {
	svc := services.From(ctx)
	cfg := svc.Config
	logger := observability.NewLogger(cfg.LogLevel, cfg.LogFormat)

	pool := db.From(ctx).Pool()
	rdb := redis.From(ctx)

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var (
		sink          server.PositionSink
		runner        *pipeline.Runner
		consumer      *pipeline.StreamConsumer
		geocodeWkr    *pipeline.GeocodeWorker
		alertConsumer *alerts.EventConsumer
	)

	runListeners := cfg.Role == "all" || cfg.Role == "ingest"
	runPipeline := cfg.PipelineEnabled && (cfg.Role == "all" || cfg.Role == "worker")

	if runPipeline {
		if err := pipeline.MaintainPartitions(sigCtx, pool, cfg.PositionsPartitionMonthsAhead, cfg.PositionsRetentionDays, logger); err != nil {
			logger.Warn("initial positions partition maintenance failed", "err", err)
		}

		batchRepo := repositories.NewPositionBatchRepo(pool)
		var gfEval pipeline.GeofenceEvaluator
		if cfg.GeofenceEvalEnabled {
			gfEval = repositories.NewGeofenceEvalRepo(pool, cfg.GeofenceEmptyCacheTTL)
		}

		pMetrics := pipeline.NewMetrics()
		if cfg.GeocoderEnabled {
			geocoder := geo.NewNominatimGeocoder(cfg.GeocoderURL, cfg.GeocoderUserAgent, cfg.GeocoderTimeout)
			geocodeWkr = pipeline.NewGeocodeWorker(
				true, geocoder, batchRepo, rdb,
				cfg.GeocoderCacheTTL, cfg.GeocoderRateLimitRPS,
				cfg.GeocoderQueueSize, cfg.GeocoderGeohashPrecision,
				cfg.GeocoderMinMoveM, pMetrics, logger,
			)
			geocodeWkr.Start(sigCtx)
		}

		stateStore := pipeline.NewRedisStateStore(rdb, batchRepo, cfg.PipelineStateCacheTTL)
		txSink := pipeline.NewRedisTransitionSink(rdb, cfg.PipelineEventsStreamKey, 100000)
		livePub := pipeline.NewRedisLivePublisher(rdb, cfg.PipelineLiveChannel)

		runner = pipeline.NewRunner(
			pipeline.RunnerConfig{
				Workers:         cfg.PipelineWorkers,
				QueueSize:       cfg.IngestQueueSize,
				BatchSize:       cfg.PipelineBatchSize,
				BatchMaxWait:    cfg.PipelineBatchMaxWait,
				FutureSkew:      cfg.FilterFutureSkew,
				MaxJumpSpeedKPH: cfg.FilterMaxJumpSpeed,
				MotionSpeedKPH:  cfg.MotionSpeedKPH,
				MotionStopDelay: cfg.MotionStopDelay,
				HoursMaxGap:     cfg.HoursMaxGap,
				GeocodeMinMoveM: cfg.GeocoderMinMoveM,
				Filter: pipeline.FilterConfig{
					Enabled:      cfg.FilterEnable,
					Invalid:      cfg.FilterInvalid,
					Zero:         cfg.FilterZero,
					MaxSpeedKPH:  cfg.FilterMaxSpeedKPH,
					MaxHDOP:      cfg.FilterMaxHDOP,
					MaxAccuracyM: cfg.FilterMaxAccuracyM,
					Duplicate:    cfg.FilterDuplicate,
					MinDistanceM: cfg.FilterMinDistanceM,
					MinPeriod:    cfg.FilterMinPeriod,
					SkipLimit:    cfg.FilterSkipLimit,
				},
			},
			stateStore, batchRepo, batchRepo, gfEval, txSink, livePub, geocodeWkr, pMetrics, logger,
		)
		runner.Start(sigCtx)
		sink = runner

		if cfg.Role == "worker" {
			consumer = pipeline.NewStreamConsumer(
				rdb, cfg.PipelineStreamKey, cfg.PipelineConsumerGroup,
				"worker-"+uuid.NewString()[:8], cfg.PipelineClaimIdle, runner, logger,
			)
			if err := consumer.Start(sigCtx); err != nil {
				return err
			}
		}
	}

	if cfg.AlertsEnabled && (cfg.Role == "all" || cfg.Role == "worker") {
		box, err := alerts.NewSecretBox(cfg.WebhookSecretKey)
		if err != nil {
			return err
		}
		alertsRepo := repositories.NewAlertsRepo(pool, box)
		cooldown := alerts.NewCooldownLimiter(rdb, time.Duration(cfg.AlertsDefaultCooldownSeconds)*time.Second)
		smtpNotifier := notifiers.NewSMTPNotifier(cfg.MailHost, cfg.MailPort, cfg.MailFromAddress, cfg.MailFromName, 10*time.Second)
		whNotifier := notifiers.NewWebhookNotifier(cfg.AlertsWebhookTimeout, cfg.AlertsWebhookMaxRetries, cfg.WebhookAllowPrivateCIDRs)
		webNotifier := notifiers.NewWebPushNotifier(rdb, cfg.AlertsLiveChannel)
		engine := alerts.NewEngine(alertsRepo, cooldown, logger, smtpNotifier, whNotifier, webNotifier)

		alertConsumer = alerts.NewEventConsumer(rdb, cfg.PipelineEventsStreamKey, "alerts-workers", "alerts-"+uuid.NewString()[:8], engine, logger)
		if err := alertConsumer.Start(sigCtx); err != nil {
			logger.Warn("alerts stream consumer failed to start", "err", err)
		}
		sweeper := alerts.NewOfflineSweeper(alertsRepo, engine, cfg.AlertsOfflineSweepInterval, cfg.AlertsOfflineTimeout, logger)
		go sweeper.Run(sigCtx)
	}

	var mgr *server.Manager
	if runListeners {
		if sink == nil {
			sink = pipeline.NewRedisStreamSink(rdb, cfg.PipelineStreamKey, cfg.IngestQueueSize)
		}
		resolver := session.NewCachedDeviceResolver(
			repositories.NewDeviceResolverRepo(pool),
			rdb,
			logger,
			cfg.IngestDeviceCacheTTL,
			cfg.IngestUnknownCacheTTL,
		)
		resolver.StartInvalidationSubscriber(sigCtx)
		sessMgr := session.NewSessionManager(resolver)
		unknownRec := session.NewUnknownDeviceRecorder(
			cfg.IngestLogUnknown,
			cfg.IngestUnknownMaxRows,
			repositories.NewUnknownDeviceRepo(pool),
			logger,
		)
		metrics := server.NewMetrics()
		registry := protocol.NewRegistry()
		if err := register.RegisterAll(registry, cfg); err != nil {
			return err
		}
		mgr = server.NewManager(cfg, logger, registry, sessMgr, sink, unknownRec, metrics)
		if err := mgr.Start(sigCtx); err != nil {
			return err
		}
	}

	c.Successf("GPS ingestion engine started (role=%s, protocols=%v, pipeline=%v).", cfg.Role, cfg.IngestProtocols, runPipeline)

	<-sigCtx.Done()
	drainCtx, cancel := context.WithTimeout(context.Background(), max(cfg.IngestDrainTimeout, 5*time.Second))
	defer cancel()
	if mgr != nil {
		_ = mgr.Stop(drainCtx)
	}
	if consumer != nil {
		consumer.Stop()
	}
	if alertConsumer != nil {
		alertConsumer.Stop()
	}
	if runner != nil {
		_ = runner.Close(drainCtx)
	}
	if geocodeWkr != nil {
		geocodeWkr.Close()
	}
	return nil
}
