package apiv1

import (
	"go.laravel.com/web"

	"app/internal/tracking/server"
	"app/services"
)

// IngestStatus returns safe operational ingestion metrics (no IMEIs or client IPs).
// Gated strictly to owner/admin via policies.PermAuditRead.
func IngestStatus(r *web.Request) *web.Response {
	cfg := services.From(r).Config
	snap := server.MetricsSnapshot{
		Protocols: map[string]server.ProtoSnapshot{},
	}
	return web.JSON(map[string]any{
		"enabled":        cfg.IngestEnabled,
		"role":           cfg.Role,
		"healthy":        !cfg.IngestEnabled,
		"uptime_seconds": snap.UptimeSeconds,
		"queue_depth":    snap.QueueDepth,
		"queue_capacity": cfg.IngestQueueSize,
		"sessions":       snap.Sessions,
		"protocols":      snap.Protocols,
	})
}
