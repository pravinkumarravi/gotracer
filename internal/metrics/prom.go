package metrics

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Registry holds bounded-cardinality Prometheus counters and gauges for Traccar Go.
// Only fixed keys (and bounded protocol names) are permitted — never device IDs or IMEIs.
type Registry struct {
	startedAt time.Time

	pipelineReceived      atomic.Int64
	pipelineFiltered      atomic.Int64
	pipelinePersisted     atomic.Int64
	pipelineDeduplicated  atomic.Int64
	pipelineOutOfOrder    atomic.Int64
	pipelineBatchFlushes  atomic.Int64
	pipelineBatchErrors   atomic.Int64
	pipelineGeofenceEvals atomic.Int64

	alertsEmitted   atomic.Int64
	alertsDelivered atomic.Int64
	alertsFailed    atomic.Int64
	commandsSent    atomic.Int64
	commandsExpired atomic.Int64
	commandsFailed  atomic.Int64

	mu      sync.RWMutex
	byProto map[string]*protoMetrics
}

type protoMetrics struct {
	activeConns atomic.Int64
	framesOK    atomic.Int64
	framesErr   atomic.Int64
	overflows   atomic.Int64
	acksSent    atomic.Int64
}

func NewRegistry() *Registry {
	return &Registry{
		startedAt: time.Now().UTC(),
		byProto:   make(map[string]*protoMetrics),
	}
}

func (r *Registry) proto(name string) *protoMetrics {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		key = "unknown"
	}
	r.mu.RLock()
	pm, ok := r.byProto[key]
	r.mu.RUnlock()
	if ok {
		return pm
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if pm, ok = r.byProto[key]; ok {
		return pm
	}
	pm = &protoMetrics{}
	r.byProto[key] = pm
	return pm
}

func (r *Registry) SetProtocolSnapshot(name string, activeConns, framesOK, framesErr, overflows, acksSent int64) {
	pm := r.proto(name)
	pm.activeConns.Store(activeConns)
	pm.framesOK.Store(framesOK)
	pm.framesErr.Store(framesErr)
	pm.overflows.Store(overflows)
	pm.acksSent.Store(acksSent)
}

func (r *Registry) SetPipelineCounters(received, filtered, persisted, dedup, outOfOrder, flushes, batchErrs, gfEvals int64) {
	r.pipelineReceived.Store(received)
	r.pipelineFiltered.Store(filtered)
	r.pipelinePersisted.Store(persisted)
	r.pipelineDeduplicated.Store(dedup)
	r.pipelineOutOfOrder.Store(outOfOrder)
	r.pipelineBatchFlushes.Store(flushes)
	r.pipelineBatchErrors.Store(batchErrs)
	r.pipelineGeofenceEvals.Store(gfEvals)
}

func (r *Registry) IncAlertsEmitted()   { r.alertsEmitted.Add(1) }
func (r *Registry) IncAlertsDelivered() { r.alertsDelivered.Add(1) }
func (r *Registry) IncAlertsFailed()    { r.alertsFailed.Add(1) }
func (r *Registry) IncCommandsSent()    { r.commandsSent.Add(1) }
func (r *Registry) IncCommandsExpired() { r.commandsExpired.Add(1) }
func (r *Registry) IncCommandsFailed()  { r.commandsFailed.Add(1) }

// Render outputs Prometheus text exposition format 0.0.4.
func (r *Registry) Render() string {
	var b strings.Builder
	uptime := int64(time.Since(r.startedAt).Seconds())

	writeGauge(&b, "traccar_uptime_seconds", "Seconds since server metrics initialization.", uptime)
	writeCounter(&b, "traccar_pipeline_received_total", "Total positions received by pipeline.", r.pipelineReceived.Load())
	writeCounter(&b, "traccar_pipeline_filtered_total", "Total positions suppressed by filters.", r.pipelineFiltered.Load())
	writeCounter(&b, "traccar_pipeline_persisted_total", "Total positions persisted to Postgres.", r.pipelinePersisted.Load())
	writeCounter(&b, "traccar_pipeline_deduplicated_total", "Total duplicate positions skipped.", r.pipelineDeduplicated.Load())
	writeCounter(&b, "traccar_pipeline_out_of_order_total", "Total historical out-of-order replays.", r.pipelineOutOfOrder.Load())
	writeCounter(&b, "traccar_pipeline_batch_flushes_total", "Total batch insert flushes.", r.pipelineBatchFlushes.Load())
	writeCounter(&b, "traccar_pipeline_batch_errors_total", "Total failed batch inserts.", r.pipelineBatchErrors.Load())
	writeCounter(&b, "traccar_pipeline_geofence_evals_total", "Total PostGIS geofence evaluations.", r.pipelineGeofenceEvals.Load())

	writeCounter(&b, "traccar_alerts_emitted_total", "Total alert events emitted.", r.alertsEmitted.Load())
	writeCounter(&b, "traccar_alerts_delivered_total", "Total alert channel deliveries succeeded.", r.alertsDelivered.Load())
	writeCounter(&b, "traccar_alerts_failed_total", "Total alert channel deliveries failed.", r.alertsFailed.Load())

	writeCounter(&b, "traccar_commands_sent_total", "Total outbound device commands written.", r.commandsSent.Load())
	writeCounter(&b, "traccar_commands_expired_total", "Total outbound device commands expired.", r.commandsExpired.Load())
	writeCounter(&b, "traccar_commands_failed_total", "Total outbound device commands failed.", r.commandsFailed.Load())

	r.mu.RLock()
	names := make([]string, 0, len(r.byProto))
	for name := range r.byProto {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > 0 {
		b.WriteString("# HELP traccar_ingest_connections_active Active tracker connections by protocol.\n")
		b.WriteString("# TYPE traccar_ingest_connections_active gauge\n")
		for _, n := range names {
			fmt.Fprintf(&b, "traccar_ingest_connections_active{protocol=%q} %d\n", n, r.byProto[n].activeConns.Load())
		}
		b.WriteString("# HELP traccar_ingest_frames_decoded_total Decoded frames by protocol.\n")
		b.WriteString("# TYPE traccar_ingest_frames_decoded_total counter\n")
		for _, n := range names {
			fmt.Fprintf(&b, "traccar_ingest_frames_decoded_total{protocol=%q} %d\n", n, r.byProto[n].framesOK.Load())
		}
		b.WriteString("# HELP traccar_ingest_frames_error_total Decode errors by protocol.\n")
		b.WriteString("# TYPE traccar_ingest_frames_error_total counter\n")
		for _, n := range names {
			fmt.Fprintf(&b, "traccar_ingest_frames_error_total{protocol=%q} %d\n", n, r.byProto[n].framesErr.Load())
		}
		b.WriteString("# HELP traccar_ingest_frame_overflow_total Oversized frame drops by protocol.\n")
		b.WriteString("# TYPE traccar_ingest_frame_overflow_total counter\n")
		for _, n := range names {
			fmt.Fprintf(&b, "traccar_ingest_frame_overflow_total{protocol=%q} %d\n", n, r.byProto[n].overflows.Load())
		}
		b.WriteString("# HELP traccar_ingest_acks_sent_total ACKs written by protocol.\n")
		b.WriteString("# TYPE traccar_ingest_acks_sent_total counter\n")
		for _, n := range names {
			fmt.Fprintf(&b, "traccar_ingest_acks_sent_total{protocol=%q} %d\n", n, r.byProto[n].acksSent.Load())
		}
	}
	r.mu.RUnlock()

	return b.String()
}

// Handler returns an HTTP handler serving Prometheus metrics with optional constant-time Bearer token auth.
// When isProd is true and token is empty, /metrics refuses access (403) so metrics are never accidentally public.
func (r *Registry) Handler(bearerToken string, isProd bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if isProd && bearerToken == "" {
			http.Error(w, "metrics token not configured", http.StatusForbidden)
			return
		}
		if bearerToken != "" {
			auth := req.Header.Get("Authorization")
			want := "Bearer " + bearerToken
			if len(auth) != len(want) || subtle.ConstantTimeCompare([]byte(auth), []byte(want)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(r.Render()))
	})
}

func writeCounter(b *strings.Builder, name, help string, val int64) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s counter\n%s %d\n", name, help, name, name, val)
}

func writeGauge(b *strings.Builder, name, help string, val int64) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n%s %d\n", name, help, name, name, val)
}
