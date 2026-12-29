package apiv1

import (
	"go.laravel.com/web"

	"app/internal/tracking/pipeline"
	"app/services"
)

// PipelineStatus returns safe operational pipeline metrics (no device IDs or coordinates).
// Gated strictly to owner/admin via policies.PermAuditRead.
func PipelineStatus(r *web.Request) *web.Response {
	cfg := services.From(r).Config
	snap := pipeline.MetricsSnapshot{
		QueueCapacity: cfg.IngestQueueSize,
	}
	return web.JSON(map[string]any{
		"enabled":              cfg.PipelineEnabled,
		"role":                 cfg.Role,
		"workers":              cfg.PipelineWorkers,
		"batch_size":           cfg.PipelineBatchSize,
		"stream_key":           cfg.PipelineStreamKey,
		"consumer_group":       cfg.PipelineConsumerGroup,
		"geofence_eval":        cfg.GeofenceEvalEnabled,
		"geocoder_enabled":     cfg.GeocoderEnabled,
		"healthy":              true,
		"uptime_seconds":       snap.UptimeSeconds,
		"queue_depth":          snap.QueueDepth,
		"queue_capacity":       snap.QueueCapacity,
		"received_total":       snap.ReceivedTotal,
		"filtered_total":       snap.FilteredTotal,
		"persisted_total":      snap.PersistedTotal,
		"deduplicated_total":   snap.DeduplicatedTotal,
		"out_of_order_total":   snap.OutOfOrderTotal,
		"batch_flushes_total":  snap.BatchFlushesTotal,
		"batch_errors_total":   snap.BatchErrorsTotal,
		"geofence_evals_total": snap.GeofenceEvalsTotal,
		"geofence_changes":     snap.GeofenceChanges,
		"transitions_emitted":  snap.TransitionsEmitted,
		"geocode_enqueued":     snap.GeocodeEnqueued,
		"geocode_hits":         snap.GeocodeHits,
		"geocode_misses":       snap.GeocodeMisses,
		"geocode_dropped":      snap.GeocodeDropped,
	})
}
