package session

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"app/internal/tracking/protocol"
)

// ConnSession represents one active TCP socket, logical UDP peer, or ephemeral HTTP request.
// Lock ordering invariant: writeMu MUST NEVER acquire mu or manager.mu.
type ConnSession struct {
	id          string
	proto       string
	transport   protocol.Transport
	remoteIP    string
	connectedAt time.Time
	mgr         *SessionManager

	lastSeenNano atomic.Int64

	mu     sync.Mutex
	bound  bool
	device protocol.DeviceIdentity
	state  map[string]any

	writeMu sync.Mutex
	writer  func([]byte) error
	closer  func() error
	closed  bool
}

func NewConnSession(id, proto string, transport protocol.Transport, remoteIP string, mgr *SessionManager, writer func([]byte) error, closer func() error) *ConnSession {
	now := time.Now().UTC()
	s := &ConnSession{
		id:          id,
		proto:       proto,
		transport:   transport,
		remoteIP:    remoteIP,
		connectedAt: now,
		mgr:         mgr,
		state:       make(map[string]any),
		writer:      writer,
		closer:      closer,
	}
	s.lastSeenNano.Store(now.UnixNano())
	return s
}

func (s *ConnSession) SessionID() string             { return s.id }
func (s *ConnSession) RemoteIP() string              { return s.remoteIP }
func (s *ConnSession) Protocol() string              { return s.proto }
func (s *ConnSession) Transport() protocol.Transport { return s.transport }

func (s *ConnSession) Touch() {
	s.lastSeenNano.Store(time.Now().UTC().UnixNano())
}

func (s *ConnSession) LastSeen() time.Time {
	return time.Unix(0, s.lastSeenNano.Load()).UTC()
}

func (s *ConnSession) GetDevice() (protocol.DeviceIdentity, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.device, s.bound
}

func (s *ConnSession) BindDevice(ctx context.Context, uniqueID string) (protocol.DeviceIdentity, error) {
	if s.mgr == nil {
		return protocol.DeviceIdentity{}, protocol.ErrUnknownDevice
	}
	return s.mgr.BindDevice(ctx, s, uniqueID)
}

func (s *ConnSession) GetState(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.state[key]
	return v, ok
}

func (s *ConnSession) SetState(key string, val any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[key] = val
}

func (s *ConnSession) DeleteState(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state, key)
}

func (s *ConnSession) Write(payload []byte) error {
	if len(payload) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.closed {
		return protocol.ErrSessionClosed
	}
	if s.writer == nil {
		return protocol.ErrSessionClosed
	}
	return s.writer(payload)
}

func (s *ConnSession) Close() error {
	s.writeMu.Lock()
	if s.closed {
		s.writeMu.Unlock()
		return nil
	}
	s.closed = true
	closer := s.closer
	s.writeMu.Unlock()
	if closer != nil {
		return closer()
	}
	return nil
}

// SessionSnapshot summarizes active sessions without leaking IMEIs or IPs.
type SessionSnapshot struct {
	TotalActive int            `json:"total_active"`
	BoundCount  int            `json:"bound_devices"`
	ByProtocol  map[string]int `json:"by_protocol"`
}

// SessionManager tracks active tracker connections with compare-and-delete reconnect takeover.
type SessionManager struct {
	resolver DeviceResolver

	mu         sync.RWMutex
	byID       map[string]*ConnSession
	byDeviceID map[uuid.UUID]*ConnSession
	byUniqueID map[string]*ConnSession
}

func NewSessionManager(resolver DeviceResolver) *SessionManager {
	return &SessionManager{
		resolver:   resolver,
		byID:       make(map[string]*ConnSession),
		byDeviceID: make(map[uuid.UUID]*ConnSession),
		byUniqueID: make(map[string]*ConnSession),
	}
}

func (m *SessionManager) Register(s *ConnSession) {
	m.mu.Lock()
	m.byID[s.id] = s
	m.mu.Unlock()
}

func (m *SessionManager) GetByID(id string) (*ConnSession, bool) {
	m.mu.RLock()
	s, ok := m.byID[id]
	m.mu.RUnlock()
	return s, ok
}

func (m *SessionManager) BindDevice(ctx context.Context, s *ConnSession, uniqueID string) (protocol.DeviceIdentity, error) {
	if m.resolver == nil {
		return protocol.DeviceIdentity{}, protocol.ErrUnknownDevice
	}
	dev, err := m.resolver.Resolve(ctx, uniqueID)
	if err != nil {
		return protocol.DeviceIdentity{}, err
	}

	s.mu.Lock()
	s.bound = true
	s.device = dev
	s.mu.Unlock()

	var stale *ConnSession
	m.mu.Lock()
	if prev, ok := m.byDeviceID[dev.ID]; ok && prev.id != s.id && prev.transport == protocol.TransportTCP {
		stale = prev
	}
	m.byID[s.id] = s
	m.byDeviceID[dev.ID] = s
	m.byUniqueID[dev.UniqueID] = s
	m.mu.Unlock()

	// Close zombie socket strictly outside manager lock.
	if stale != nil {
		_ = stale.Close()
	}
	return dev, nil
}

// Unregister performs compare-and-delete so slow cleanup of a superseded socket
// never evicts the newly connected replacement session.
func (m *SessionManager) Unregister(s *ConnSession) {
	dev, bound := s.GetDevice()

	m.mu.Lock()
	delete(m.byID, s.id)
	if bound {
		if cur, ok := m.byDeviceID[dev.ID]; ok && cur == s {
			delete(m.byDeviceID, dev.ID)
		}
		if cur, ok := m.byUniqueID[dev.UniqueID]; ok && cur == s {
			delete(m.byUniqueID, dev.UniqueID)
		}
	}
	m.mu.Unlock()
}

// SendToDevice writes an outbound payload to an active device session.
func (m *SessionManager) SendToDevice(_ context.Context, deviceID uuid.UUID, payload []byte) error {
	m.mu.RLock()
	s, ok := m.byDeviceID[deviceID]
	m.mu.RUnlock()
	if !ok {
		return protocol.ErrDeviceNotConnected
	}
	return s.Write(payload)
}

// ReapIdleUDP unregisters logical UDP peer sessions idle longer than maxIdle.
func (m *SessionManager) ReapIdleUDP(maxIdle time.Duration) int {
	cutoff := time.Now().UTC().Add(-maxIdle)
	var stale []*ConnSession

	m.mu.RLock()
	for _, s := range m.byID {
		if s.transport == protocol.TransportUDP && s.LastSeen().Before(cutoff) {
			stale = append(stale, s)
		}
	}
	m.mu.RUnlock()

	for _, s := range stale {
		m.Unregister(s)
		_ = s.Close()
	}
	return len(stale)
}

func (m *SessionManager) Snapshot() SessionSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	byProto := make(map[string]int)
	for _, s := range m.byID {
		byProto[s.proto]++
	}
	return SessionSnapshot{
		TotalActive: len(m.byID),
		BoundCount:  len(m.byDeviceID),
		ByProtocol:  byProto,
	}
}
