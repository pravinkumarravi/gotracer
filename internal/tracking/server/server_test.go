package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/config"
	"app/internal/tracking/protocol"
	"app/internal/tracking/server"
	"app/internal/tracking/session"
)

type staticStore struct {
	mu   sync.RWMutex
	devs map[string]protocol.DeviceIdentity
}

func (s *staticStore) FindByUniqueID(_ context.Context, uid string) (protocol.DeviceIdentity, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.devs[uid]
	return d, ok, nil
}

func testConfig() *config.Config {
	return &config.Config{
		IngestEnabled:             true,
		IngestBindAddr:            "127.0.0.1",
		IngestProtocols:           []string{"linejson", "lineudp", "linehttp"},
		IngestMaxFrameBytes:       512,
		IngestReadTimeout:         5 * time.Second,
		IngestWriteTimeout:        2 * time.Second,
		IngestFrameTimeout:        300 * time.Millisecond,
		IngestMaxHTTPBodyBytes:    2048,
		IngestMaxConnections:      500,
		IngestMaxConnsPerIP:       500,
		IngestConnRatePerSec:      1000,
		IngestConnRateBurst:       1000,
		IngestUDPWorkers:          4,
		IngestUDPQueueSize:        256,
		IngestQueueSize:           1024,
		IngestQueuePolicy:         "block_with_timeout",
		IngestQueueEnqueueTimeout: 2 * time.Second,
		IngestDrainTimeout:        3 * time.Second,
	}
}

func TestTCP_FragmentedCoalescedOverflowAndSlowloris(t *testing.T) {
	store := &staticStore{devs: map[string]protocol.DeviceIdentity{
		"860000000000001": {ID: uuid.New(), OrganizationID: uuid.New(), UniqueID: "860000000000001"},
	}}
	cfg := testConfig()
	reg := protocol.NewRegistry()
	require.NoError(t, reg.Register(lineJSONProto{name: "linejson", transport: protocol.TransportTCP, port: 0, maxBytes: 512}))

	var received atomic.Int64
	metrics := server.NewMetrics()
	sink := server.NewBufferedSink(128, cfg.IngestQueuePolicy, cfg.IngestQueueEnqueueTimeout, func(context.Context, protocol.RawPosition) error {
		received.Add(1)
		return nil
	}, metrics, nil)
	mgr := server.NewManager(cfg, nil, reg, session.NewSessionManager(session.NewCachedDeviceResolver(store, nil, nil, time.Minute, time.Minute)), sink, nil, metrics)
	require.NoError(t, mgr.Start(context.Background()))
	defer func() { _ = mgr.Stop(context.Background()) }()

	addr := mgr.ListenerAddr("linejson")

	// 1. Fragmented 1-byte writes.
	conn, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	defer conn.Close()
	r := bufio.NewReader(conn)
	login := []byte(`{"type":"login","id":"860000000000001"}` + "\n")
	for _, b := range login {
		_, wErr := conn.Write([]byte{b})
		require.NoError(t, wErr)
		time.Sleep(1 * time.Millisecond)
	}
	ack, err := r.ReadString('\n')
	require.NoError(t, err)
	assert.Contains(t, ack, `"ok":true`)

	// 2. Coalesced 10-frame burst.
	var burst bytes.Buffer
	for i := range 10 {
		fmt.Fprintf(&burst, "{\"type\":\"pos\",\"lat\":13.08,\"lon\":80.27,\"speed\":42,\"seq\":%d}\n", i)
	}
	_, err = conn.Write(burst.Bytes())
	require.NoError(t, err)
	for range 10 {
		line, rErr := r.ReadString('\n')
		require.NoError(t, rErr)
		assert.Contains(t, line, `"ok":true`)
	}
	assert.Eventually(t, func() bool { return received.Load() == 10 }, 2*time.Second, 10*time.Millisecond)

	// 3. Oversized frame closes socket and bumps overflow counter.
	cBad, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	_, _ = cBad.Write(bytes.Repeat([]byte("a"), 600))
	_ = cBad.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 16)
	_, _ = cBad.Read(buf)
	_ = cBad.Close()
	assert.Eventually(t, func() bool { return metrics.Snapshot(sink, nil).Protocols["linejson"].FrameOverflow >= 1 }, 2*time.Second, 10*time.Millisecond)

	// 4. Slowloris partial frame times out promptly.
	cSlow, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	defer cSlow.Close()
	_, err = cSlow.Write([]byte(`{"type":"lo`))
	require.NoError(t, err)
	_ = cSlow.SetReadDeadline(time.Now().Add(time.Second))
	_, err = cSlow.Read(buf)
	assert.ErrorIs(t, err, io.EOF)
}

func TestTCP_ConcurrentAckAndOutboundCommandSafety(t *testing.T) {
	devID := uuid.New()
	store := &staticStore{devs: map[string]protocol.DeviceIdentity{
		"860000000000002": {ID: devID, OrganizationID: uuid.New(), UniqueID: "860000000000002"},
	}}
	cfg := testConfig()
	reg := protocol.NewRegistry()
	require.NoError(t, reg.Register(lineJSONProto{name: "linejson", transport: protocol.TransportTCP, port: 0, maxBytes: 512}))

	sessMgr := session.NewSessionManager(session.NewCachedDeviceResolver(store, nil, nil, time.Minute, time.Minute))
	sink := server.NewBufferedSink(256, cfg.IngestQueuePolicy, cfg.IngestQueueEnqueueTimeout, nil, nil, nil)
	mgr := server.NewManager(cfg, nil, reg, sessMgr, sink, nil, nil)
	require.NoError(t, mgr.Start(context.Background()))
	defer func() { _ = mgr.Stop(context.Background()) }()

	conn, err := net.Dial("tcp", mgr.ListenerAddr("linejson"))
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.Write([]byte(`{"type":"login","id":"860000000000002"}` + "\n"))
	require.NoError(t, err)
	r := bufio.NewReader(conn)
	_, err = r.ReadString('\n')
	require.NoError(t, err)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 50 {
			_, _ = fmt.Fprintf(conn, "{\"type\":\"pos\",\"lat\":13.08,\"lon\":80.27,\"seq\":%d}\n", i)
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			_ = sessMgr.SendToDevice(context.Background(), devID, []byte(`{"type":"cmd","cmd":"ping"}`+"\n"))
		}
	}()

	validLines := 0
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for validLines < 100 {
		line, rErr := r.ReadString('\n')
		require.NoError(t, rErr)
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &m), "interleaved corrupted frame: %q", line)
		validLines++
	}
	wg.Wait()
	assert.Equal(t, 100, validLines)
}

func TestUDP_RoundTripAndHTTPGuardrails(t *testing.T) {
	store := &staticStore{devs: map[string]protocol.DeviceIdentity{
		"860000000000003": {ID: uuid.New(), OrganizationID: uuid.New(), UniqueID: "860000000000003"},
	}}
	cfg := testConfig()
	cfg.IngestTrustedProxies = []string{"127.0.0.1/32"}
	reg := protocol.NewRegistry()
	require.NoError(t, reg.Register(lineJSONProto{name: "lineudp", transport: protocol.TransportUDP, port: 0, maxBytes: 512}))
	require.NoError(t, reg.Register(lineJSONProto{name: "linehttp", transport: protocol.TransportHTTP, port: 0, maxBytes: 512, enqueueFirst: true}))

	sink := server.NewBufferedSink(64, "drop_newest", 100*time.Millisecond, nil, nil, nil)
	mgr := server.NewManager(cfg, nil, reg, session.NewSessionManager(session.NewCachedDeviceResolver(store, nil, nil, time.Minute, time.Minute)), sink, nil, nil)
	require.NoError(t, mgr.Start(context.Background()))
	defer func() { _ = mgr.Stop(context.Background()) }()

	// UDP login round-trip.
	uconn, err := net.Dial("udp", mgr.ListenerAddr("lineudp"))
	require.NoError(t, err)
	defer uconn.Close()
	_, err = uconn.Write([]byte(`{"type":"login","id":"860000000000003"}`))
	require.NoError(t, err)
	_ = uconn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 128)
	n, err := uconn.Read(buf)
	require.NoError(t, err)
	assert.Contains(t, string(buf[:n]), `"ok":true`)

	// HTTP oversized body -> 413.
	httpURL := "http://" + mgr.ListenerAddr("linehttp") + "/?id=860000000000003"
	resp, err := http.Post(httpURL, "text/plain", strings.NewReader(strings.Repeat("x", 3000)))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode)

	// HTTP valid request -> 200.
	resp, err = http.Post(httpURL, "text/plain", strings.NewReader("ok"))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestManager_StartupRollbackOnPortCollision(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer occupied.Close()
	busyPort := occupied.Addr().(*net.TCPAddr).Port

	cfg := testConfig()
	cfg.IngestProtocols = []string{"a_ok", "b_busy"}
	reg := protocol.NewRegistry()
	require.NoError(t, reg.Register(lineJSONProto{name: "a_ok", transport: protocol.TransportTCP, port: 0, maxBytes: 512}))
	require.NoError(t, reg.Register(lineJSONProto{name: "b_busy", transport: protocol.TransportTCP, port: busyPort, maxBytes: 512}))

	mgr := server.NewManager(cfg, nil, reg, session.NewSessionManager(nil), nil, nil, nil)
	err = mgr.Start(context.Background())
	require.Error(t, err)
	assert.Error(t, mgr.HealthCheck(context.Background()))
}

func TestTCP_Load10kPositionsNoGoroutineLeak(t *testing.T) {
	baseGoroutines := runtime.NumGoroutine()
	store := &staticStore{devs: make(map[string]protocol.DeviceIdentity)}
	for i := range 200 {
		uid := fmt.Sprintf("8600000000%05d", i)
		store.devs[uid] = protocol.DeviceIdentity{ID: uuid.New(), OrganizationID: uuid.New(), UniqueID: uid}
	}

	cfg := testConfig()
	cfg.IngestQueueSize = 16384
	reg := protocol.NewRegistry()
	require.NoError(t, reg.Register(lineJSONProto{name: "linejson", transport: protocol.TransportTCP, port: 0, maxBytes: 512}))

	var received atomic.Int64
	sink := server.NewBufferedSink(cfg.IngestQueueSize, cfg.IngestQueuePolicy, cfg.IngestQueueEnqueueTimeout, func(context.Context, protocol.RawPosition) error {
		received.Add(1)
		return nil
	}, nil, nil)
	mgr := server.NewManager(cfg, nil, reg, session.NewSessionManager(session.NewCachedDeviceResolver(store, nil, nil, time.Minute, time.Minute)), sink, nil, nil)
	require.NoError(t, mgr.Start(context.Background()))

	addr := mgr.ListenerAddr("linejson")
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				return
			}
			defer conn.Close()
			uid := fmt.Sprintf("8600000000%05d", idx)
			_, _ = fmt.Fprintf(conn, "{\"type\":\"login\",\"id\":\"%s\"}\n", uid)
			r := bufio.NewReader(conn)
			_, _ = r.ReadString('\n')
			for s := range 50 {
				_, _ = fmt.Fprintf(conn, "{\"type\":\"pos\",\"lat\":13.08,\"lon\":80.27,\"seq\":%d}\n", s)
			}
			for range 50 {
				_, _ = r.ReadString('\n')
			}
		}(i)
	}
	wg.Wait()
	require.Eventually(t, func() bool { return received.Load() == 10000 }, 5*time.Second, 20*time.Millisecond)
	require.NoError(t, mgr.Stop(context.Background()))
	assert.Eventually(t, func() bool { return runtime.NumGoroutine() <= baseGoroutines+10 }, 2*time.Second, 20*time.Millisecond)
}
