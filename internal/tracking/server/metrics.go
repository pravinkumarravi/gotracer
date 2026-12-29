package server

import (
	"sync"
	"sync/atomic"
	"time"

	"app/internal/tracking/session"
)

type ProtoCounters struct {
	connectionsActive   atomic.Int64
	connectionsAccepted atomic.Int64
	connectionsRejected atomic.Int64
	framesDecoded       atomic.Int64
	framesError         atomic.Int64
	frameOverflow       atomic.Int64
	positionsEnqueued   atomic.Int64
	positionsDropped    atomic.Int64
	unknownDevices      atomic.Int64
	acksSent            atomic.Int64
	commandsSent        atomic.Int64
}

type ProtoSnapshot struct {
	ConnectionsActive   int64 `json:"connections_active"`
	ConnectionsAccepted int64 `json:"connections_accepted_total"`
	ConnectionsRejected int64 `json:"connections_rejected_total"`
	FramesDecoded       int64 `json:"frames_decoded_total"`
	FramesError         int64 `json:"frames_error_total"`
	FrameOverflow       int64 `json:"frame_overflow_total"`
	PositionsEnqueued   int64 `json:"positions_enqueued_total"`
	PositionsDropped    int64 `json:"positions_dropped_total"`
	UnknownDevices      int64 `json:"unknown_devices_total"`
	AcksSent            int64 `json:"acks_sent_total"`
	CommandsSent        int64 `json:"commands_sent_total"`
}

type MetricsSnapshot struct {
	UptimeSeconds int64                    `json:"uptime_seconds"`
	QueueDepth    int                      `json:"queue_depth"`
	QueueCapacity int                      `json:"queue_capacity"`
	Sessions      session.SessionSnapshot  `json:"sessions"`
	Protocols     map[string]ProtoSnapshot `json:"protocols"`
}

// Metrics tracks per-protocol atomic ingestion counters.
type Metrics struct {
	startedAt time.Time
	byProto   sync.Map // string -> *ProtoCounters
}

func NewMetrics() *Metrics {
	return &Metrics{startedAt: time.Now().UTC()}
}

func (m *Metrics) forProto(name string) *ProtoCounters {
	if v, ok := m.byProto.Load(name); ok {
		return v.(*ProtoCounters)
	}
	fresh := &ProtoCounters{}
	actual, _ := m.byProto.LoadOrStore(name, fresh)
	return actual.(*ProtoCounters)
}

func (m *Metrics) IncConnActive(proto string, delta int64) {
	m.forProto(proto).connectionsActive.Add(delta)
}
func (m *Metrics) IncConnAccepted(proto string)      { m.forProto(proto).connectionsAccepted.Add(1) }
func (m *Metrics) IncConnRejected(proto string)      { m.forProto(proto).connectionsRejected.Add(1) }
func (m *Metrics) IncFramesDecoded(proto string)     { m.forProto(proto).framesDecoded.Add(1) }
func (m *Metrics) IncFramesError(proto string)       { m.forProto(proto).framesError.Add(1) }
func (m *Metrics) IncFrameOverflow(proto string)     { m.forProto(proto).frameOverflow.Add(1) }
func (m *Metrics) IncPositionsEnqueued(proto string) { m.forProto(proto).positionsEnqueued.Add(1) }
func (m *Metrics) IncPositionsDropped(proto string)  { m.forProto(proto).positionsDropped.Add(1) }
func (m *Metrics) IncUnknownDevices(proto string)    { m.forProto(proto).unknownDevices.Add(1) }
func (m *Metrics) IncAcksSent(proto string)          { m.forProto(proto).acksSent.Add(1) }
func (m *Metrics) IncCommandsSent(proto string)      { m.forProto(proto).commandsSent.Add(1) }

func (m *Metrics) Snapshot(sink PositionSink, sessMgr *session.SessionManager) MetricsSnapshot {
	protos := make(map[string]ProtoSnapshot)
	m.byProto.Range(func(k, v any) bool {
		c := v.(*ProtoCounters)
		protos[k.(string)] = ProtoSnapshot{
			ConnectionsActive:   c.connectionsActive.Load(),
			ConnectionsAccepted: c.connectionsAccepted.Load(),
			ConnectionsRejected: c.connectionsRejected.Load(),
			FramesDecoded:       c.framesDecoded.Load(),
			FramesError:         c.framesError.Load(),
			FrameOverflow:       c.frameOverflow.Load(),
			PositionsEnqueued:   c.positionsEnqueued.Load(),
			PositionsDropped:    c.positionsDropped.Load(),
			UnknownDevices:      c.unknownDevices.Load(),
			AcksSent:            c.acksSent.Load(),
			CommandsSent:        c.commandsSent.Load(),
		}
		return true
	})

	snap := MetricsSnapshot{
		UptimeSeconds: int64(time.Since(m.startedAt).Seconds()),
		Protocols:     protos,
	}
	if sink != nil {
		snap.QueueDepth = sink.Depth()
		snap.QueueCapacity = sink.Capacity()
	}
	if sessMgr != nil {
		snap.Sessions = sessMgr.Snapshot()
	}
	return snap
}
