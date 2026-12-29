package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"app/internal/config"
	"app/internal/tracking/protocol"
	"app/internal/tracking/session"
)

type startedListener interface {
	Addr() string
	Stop(ctx context.Context)
}

// Manager coordinates lifecycle, atomic startup rollback, and health checks for
// all enabled TCP, UDP, and HTTP tracker protocol listeners.
type Manager struct {
	cfg        *config.Config
	logger     *slog.Logger
	registry   *protocol.Registry
	sessMgr    *session.SessionManager
	sink       PositionSink
	unknownRec *session.UnknownDeviceRecorder
	metrics    *Metrics
	limiter    *Limiter

	mu        sync.RWMutex
	started   bool
	draining  bool
	listeners map[string]startedListener
	cancel    context.CancelFunc
}

func NewManager(cfg *config.Config, logger *slog.Logger, registry *protocol.Registry, sessMgr *session.SessionManager, sink PositionSink, unknownRec *session.UnknownDeviceRecorder, metrics *Metrics) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	if metrics == nil {
		metrics = NewMetrics()
	}
	return &Manager{
		cfg:        cfg,
		logger:     logger,
		registry:   registry,
		sessMgr:    sessMgr,
		sink:       sink,
		unknownRec: unknownRec,
		metrics:    metrics,
		limiter:    NewLimiter(cfg.IngestMaxConnections, cfg.IngestMaxConnsPerIP, cfg.IngestConnRatePerSec, cfg.IngestConnRateBurst),
		listeners:  make(map[string]startedListener),
	}
}

func (m *Manager) Metrics() *Metrics { return m.metrics }

func (m *Manager) ListenerAddr(protoName string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if ln, ok := m.listeners[protoName]; ok {
		return ln.Addr()
	}
	return ""
}

func (m *Manager) Start(parentCtx context.Context) error {
	ctx, cancel := context.WithCancel(parentCtx)
	m.limiter.StartSweeper(ctx)

	enabled, missing := m.registry.FilterRegistered(m.cfg.IngestProtocols)
	for _, name := range missing {
		m.logger.Warn("ingestion protocol allowlisted but not registered", "protocol", name)
	}

	started := make([]startedListener, 0, len(enabled))
	startedMap := make(map[string]startedListener, len(enabled))
	rollback := func() {
		cancel()
		for _, ln := range started {
			ln.Stop(context.Background())
		}
	}

	for _, p := range enabled {
		var err error
		switch p.Transport() {
		case protocol.TransportTCP:
			ln := newTCPServer(p, m.cfg, m.logger, m.limiter, m.sessMgr, m.sink, m.unknownRec, m.metrics)
			err = ln.Start(ctx)
			if err == nil {
				started = append(started, ln)
				startedMap[p.Name()] = ln
			}
		case protocol.TransportUDP:
			ln := newUDPServer(p, m.cfg, m.logger, m.limiter, m.sessMgr, m.sink, m.unknownRec, m.metrics)
			err = ln.Start(ctx)
			if err == nil {
				started = append(started, ln)
				startedMap[p.Name()] = ln
			}
		case protocol.TransportHTTP:
			ln := newHTTPServer(p, m.cfg, m.logger, m.limiter, m.sessMgr, m.sink, m.unknownRec, m.metrics)
			err = ln.Start(ctx)
			if err == nil {
				started = append(started, ln)
				startedMap[p.Name()] = ln
			}
		default:
			err = fmt.Errorf("unsupported transport %q for protocol %q", p.Transport(), p.Name())
		}
		if err != nil {
			rollback()
			return err
		}
		m.logger.Info("ingestion listener started", "protocol", p.Name(), "transport", p.Transport(), "addr", startedMap[p.Name()].Addr())
	}

	m.mu.Lock()
	m.started = true
	m.draining = false
	m.listeners = startedMap
	m.cancel = cancel
	m.mu.Unlock()
	return nil
}

func (m *Manager) HealthCheck(_ context.Context) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.started {
		return errors.New("ingestion manager not started")
	}
	if m.draining {
		return errors.New("ingestion manager draining")
	}
	return nil
}

func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return nil
	}
	m.draining = true
	cancel := m.cancel
	listeners := make([]startedListener, 0, len(m.listeners))
	for _, ln := range m.listeners {
		listeners = append(listeners, ln)
	}
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	var wg sync.WaitGroup
	for _, ln := range listeners {
		wg.Add(1)
		go func(l startedListener) {
			defer wg.Done()
			l.Stop(ctx)
		}(ln)
	}
	wg.Wait()

	if m.sink != nil {
		_ = m.sink.Close(ctx)
	}
	if m.unknownRec != nil {
		_ = m.unknownRec.Close(ctx)
	}

	m.mu.Lock()
	m.started = false
	m.listeners = make(map[string]startedListener)
	m.mu.Unlock()
	return nil
}
