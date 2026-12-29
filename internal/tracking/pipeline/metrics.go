package pipeline

import (
	"sync/atomic"
	"time"
)

// MetricsSnapshot is a safe operational summary exposed on /api/v1/pipeline/status.
type MetricsSnapshot struct {
	UptimeSeconds      int64 `json:"uptime_seconds"`
	ReceivedTotal      int64 `json:"received_total"`
	FilteredTotal      int64 `json:"filtered_total"`
	PersistedTotal     int64 `json:"persisted_total"`
	DeduplicatedTotal  int64 `json:"deduplicated_total"`
	OutOfOrderTotal    int64 `json:"out_of_order_total"`
	BatchFlushesTotal  int64 `json:"batch_flushes_total"`
	BatchErrorsTotal   int64 `json:"batch_errors_total"`
	GeofenceEvalsTotal int64 `json:"geofence_evals_total"`
	GeofenceChanges    int64 `json:"geofence_changes_total"`
	TransitionsEmitted int64 `json:"transitions_emitted_total"`
	GeocodeEnqueued    int64 `json:"geocode_enqueued_total"`
	GeocodeHits        int64 `json:"geocode_hits_total"`
	GeocodeMisses      int64 `json:"geocode_misses_total"`
	GeocodeDropped     int64 `json:"geocode_dropped_total"`
	QueueDepth         int   `json:"queue_depth"`
	QueueCapacity      int   `json:"queue_capacity"`
}

// Metrics stores lock-free pipeline counters.
type Metrics struct {
	startedAt          time.Time
	received           atomic.Int64
	filtered           atomic.Int64
	persisted          atomic.Int64
	deduplicated       atomic.Int64
	outOfOrder         atomic.Int64
	batchFlushes       atomic.Int64
	batchErrors        atomic.Int64
	geofenceEvals      atomic.Int64
	geofenceChanges    atomic.Int64
	transitionsEmitted atomic.Int64
	geocodeEnqueued    atomic.Int64
	geocodeHits        atomic.Int64
	geocodeMisses      atomic.Int64
	geocodeDropped     atomic.Int64
}

func NewMetrics() *Metrics {
	return &Metrics{startedAt: time.Now().UTC()}
}

func (m *Metrics) IncReceived()                  { m.received.Add(1) }
func (m *Metrics) IncFiltered()                  { m.filtered.Add(1) }
func (m *Metrics) AddPersisted(n int64)          { m.persisted.Add(n) }
func (m *Metrics) AddDeduplicated(n int64)       { m.deduplicated.Add(n) }
func (m *Metrics) IncOutOfOrder()                { m.outOfOrder.Add(1) }
func (m *Metrics) IncBatchFlushes()              { m.batchFlushes.Add(1) }
func (m *Metrics) IncBatchErrors()               { m.batchErrors.Add(1) }
func (m *Metrics) IncGeofenceEvals()             { m.geofenceEvals.Add(1) }
func (m *Metrics) AddGeofenceChanges(n int64)    { m.geofenceChanges.Add(n) }
func (m *Metrics) AddTransitionsEmitted(n int64) { m.transitionsEmitted.Add(n) }
func (m *Metrics) IncGeocodeEnqueued()           { m.geocodeEnqueued.Add(1) }
func (m *Metrics) IncGeocodeHits()               { m.geocodeHits.Add(1) }
func (m *Metrics) IncGeocodeMisses()             { m.geocodeMisses.Add(1) }
func (m *Metrics) IncGeocodeDropped()            { m.geocodeDropped.Add(1) }

func (m *Metrics) Snapshot(depth, capacity int) MetricsSnapshot {
	return MetricsSnapshot{
		UptimeSeconds:      int64(time.Since(m.startedAt).Seconds()),
		ReceivedTotal:      m.received.Load(),
		FilteredTotal:      m.filtered.Load(),
		PersistedTotal:     m.persisted.Load(),
		DeduplicatedTotal:  m.deduplicated.Load(),
		OutOfOrderTotal:    m.outOfOrder.Load(),
		BatchFlushesTotal:  m.batchFlushes.Load(),
		BatchErrorsTotal:   m.batchErrors.Load(),
		GeofenceEvalsTotal: m.geofenceEvals.Load(),
		GeofenceChanges:    m.geofenceChanges.Load(),
		TransitionsEmitted: m.transitionsEmitted.Load(),
		GeocodeEnqueued:    m.geocodeEnqueued.Load(),
		GeocodeHits:        m.geocodeHits.Load(),
		GeocodeMisses:      m.geocodeMisses.Load(),
		GeocodeDropped:     m.geocodeDropped.Load(),
		QueueDepth:         depth,
		QueueCapacity:      capacity,
	}
}
