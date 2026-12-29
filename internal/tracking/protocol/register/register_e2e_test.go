package register_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/config"
	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/register"
	"app/internal/tracking/server"
	"app/internal/tracking/session"
)

type memStore struct {
	devices map[string]protocol.DeviceIdentity
}

func (m *memStore) FindByUniqueID(_ context.Context, uid string) (protocol.DeviceIdentity, bool, error) {
	d, ok := m.devices[uid]
	return d, ok, nil
}

type captureSink struct {
	mu   sync.Mutex
	pos  []protocol.RawPosition
	full atomic.Bool
}

func (s *captureSink) Enqueue(_ context.Context, p protocol.RawPosition) error {
	if s.full.Load() {
		return protocol.ErrQueueFull
	}
	s.mu.Lock()
	s.pos = append(s.pos, p)
	s.mu.Unlock()
	return nil
}

func (s *captureSink) Depth() int                    { s.mu.Lock(); defer s.mu.Unlock(); return len(s.pos) }
func (s *captureSink) Capacity() int                 { return 1024 }
func (s *captureSink) Close(_ context.Context) error { return nil }

func (s *captureSink) Snapshot() []protocol.RawPosition {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]protocol.RawPosition, len(s.pos))
	copy(out, s.pos)
	return out
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

func TestAllProtocols_WireEndToEndAndBackpressure(t *testing.T) {
	cfg, err := config.LoadFrom(func(k string) (string, bool) {
		switch k {
		case "INGEST_BIND_ADDR":
			return "127.0.0.1", true
		case "INGEST_OSMAND_PORT", "INGEST_GT06_PORT", "INGEST_TELTONIKA_PORT", "INGEST_H02_PORT":
			return "0", true
		default:
			return "", false
		}
	})
	require.NoError(t, err)
	cfg.IngestReadTimeout = 5 * time.Second
	cfg.IngestFrameTimeout = 2 * time.Second
	cfg.IngestWriteTimeout = 2 * time.Second

	orgID := uuid.New()
	store := &memStore{
		devices: map[string]protocol.DeviceIdentity{
			"860000000000001": {ID: uuid.New(), OrganizationID: orgID, UniqueID: "860000000000001"},
			"356123456789012": {ID: uuid.New(), OrganizationID: orgID, UniqueID: "356123456789012"},
			"3561234567":      {ID: uuid.New(), OrganizationID: orgID, UniqueID: "3561234567"},
		},
	}

	resolver := session.NewCachedDeviceResolver(store, nil, nil, time.Minute, time.Minute)
	sessMgr := session.NewSessionManager(resolver)
	sink := &captureSink{}
	reg := protocol.NewRegistry()
	require.NoError(t, register.RegisterAll(reg, cfg))

	mgr := server.NewManager(cfg, nil, reg, sessMgr, sink, nil, server.NewMetrics())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	require.NoError(t, mgr.Start(ctx))
	defer func() { _ = mgr.Stop(context.Background()) }()

	// 1. OsmAnd GET + POST JSON
	osmandAddr := mgr.ListenerAddr("osmand")
	resp, err := http.Get("http://" + osmandAddr + "/?id=860000000000001&lat=13.0827&lon=80.2707&timestamp=1798452000&speed=24.3&bearing=180")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_ = resp.Body.Close()

	jsonBody := `{"device_id":"860000000000001","location":{"timestamp":"2026-12-28T10:00:00Z","coords":{"latitude":13.0827,"longitude":80.2707,"speed":12.5,"heading":180},"battery":{"level":0.87}}}`
	resp, err = http.Post("http://"+osmandAddr+"/", "application/json", bytes.NewBufferString(jsonBody))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_ = resp.Body.Close()

	// 2. GT06 TCP (fragmented 3 bytes at a time)
	gtConn, err := net.DialTimeout("tcp", mgr.ListenerAddr("gt06"), 2*time.Second)
	require.NoError(t, err)
	defer func() { _ = gtConn.Close() }()
	_, err = gtConn.Write(mustHex(t, "78780D01086000000000000100018CA60D0A"))
	require.NoError(t, err)
	ack := make([]byte, 10)
	_, err = io.ReadFull(gtConn, ack)
	require.NoError(t, err)
	assert.Equal(t, mustHex(t, "787805010001D9DC0D0A"), ack)

	loc := mustHex(t, "78781F121A0C1C0A0000CA016753BC089CB35C2D1CB40194281A2B00123400026A6C0D0A")
	for i := 0; i < len(loc); i += 3 {
		end := min(i+3, len(loc))
		_, err = gtConn.Write(loc[i:end])
		require.NoError(t, err)
	}
	_, err = io.ReadFull(gtConn, ack)
	require.NoError(t, err)
	assert.Equal(t, mustHex(t, "78780512000281B60D0A"), ack)

	// 3. Teltonika TCP (handshake + Codec 8 + Codec 8E)
	telConn, err := net.DialTimeout("tcp", mgr.ListenerAddr("teltonika"), 2*time.Second)
	require.NoError(t, err)
	defer func() { _ = telConn.Close() }()
	_, err = telConn.Write(mustHex(t, "000F383630303030303030303030303031"))
	require.NoError(t, err)
	one := make([]byte, 1)
	_, err = io.ReadFull(telConn, one)
	require.NoError(t, err)
	assert.Equal(t, []byte{0x01}, one)

	_, err = telConn.Write(mustHex(t, "00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716"))
	require.NoError(t, err)
	telAck := make([]byte, 4)
	_, err = io.ReadFull(telConn, telAck)
	require.NoError(t, err)
	assert.Equal(t, []byte{0, 0, 0, 1}, telAck)

	_, err = telConn.Write(mustHex(t, "00000000000000378E01000001A2BC17B500002FD8563807CC42F8000C005A0B003400EF0003000100EF010001004230D400000000000101810003414243010000F475"))
	require.NoError(t, err)
	_, err = io.ReadFull(telConn, telAck)
	require.NoError(t, err)
	assert.Equal(t, []byte{0, 0, 0, 1}, telAck)

	// 4. H02 TCP + UDP
	hTCP, err := net.DialTimeout("tcp", mgr.ListenerAddr("h02"), 2*time.Second)
	require.NoError(t, err)
	defer func() { _ = hTCP.Close() }()
	_, err = hTCP.Write([]byte("*HQ,356123456789012,V1,100000,A,1304.9620,N,08016.2420,E,025.00,180,281226,FFFFFBFF#"))
	require.NoError(t, err)

	hUDP, err := net.DialTimeout("udp", mgr.ListenerAddr("h02-udp"), 2*time.Second)
	require.NoError(t, err)
	defer func() { _ = hUDP.Close() }()
	_, err = hUDP.Write(mustHex(t, "2435612345671000002812261304962005080162420E025180FFFFFBFF000000"))
	require.NoError(t, err)

	require.Eventually(t, func() bool { return sink.Depth() >= 7 }, 2*time.Second, 20*time.Millisecond)
	assert.Len(t, sink.Snapshot(), 7)

	// 5. Backpressure check: OsmAnd returns 503 and Teltonika suppresses ACK
	sink.full.Store(true)
	resp, err = http.Get("http://" + osmandAddr + "/?id=860000000000001&lat=13.0827&lon=80.2707&timestamp=1798452000&speed=10")
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	_ = resp.Body.Close()

	_, err = telConn.Write(mustHex(t, "00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716"))
	require.NoError(t, err)
	_ = telConn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	n, _ := telConn.Read(telAck)
	assert.Zero(t, n, "Teltonika must NOT send 4-byte ACK when sink rejects enqueue")
}
