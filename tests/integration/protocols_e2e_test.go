//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/config"
	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/gt06"
	"app/internal/tracking/protocol/register"
	"app/internal/tracking/server"
	"app/internal/tracking/session"
	"app/models"
	"app/repositories"
)

type e2eCaptureSink struct {
	mu   sync.Mutex
	pos  []protocol.RawPosition
	full atomic.Bool
}

func (s *e2eCaptureSink) Enqueue(_ context.Context, p protocol.RawPosition) error {
	if s.full.Load() {
		return protocol.ErrQueueFull
	}
	s.mu.Lock()
	s.pos = append(s.pos, p)
	s.mu.Unlock()
	return nil
}

func (s *e2eCaptureSink) Depth() int                    { s.mu.Lock(); defer s.mu.Unlock(); return len(s.pos) }
func (s *e2eCaptureSink) Capacity() int                 { return 1024 }
func (s *e2eCaptureSink) Close(_ context.Context) error { return nil }

func mustDecodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

func TestProtocols_EndToEndWithPostgresAndRedis(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db := openTestSQL(t)
	rdb := redis.NewClient(&redis.Options{Addr: os.Getenv("TEST_REDIS_ADDR")})
	defer rdb.Close()

	orgs := repositories.NewOrganizationRepo(db)
	org := &models.Organization{Name: "Proto E2E Org", Slug: "proto-e2e-" + time.Now().Format("150405.000")}
	require.NoError(t, orgs.Create(ctx, org))

	devices := repositories.NewDeviceRepo(db)
	for _, uid := range []string{"860000000000001", "356123456789012", "3561234567"} {
		_, _ = db.ExecContext(ctx, `DELETE FROM devices WHERE unique_id = $1`, uid)
		dev := &models.Device{
			OrganizationID: org.ID,
			Name:           "E2E " + uid,
			UniqueID:       uid,
			ProtocolHint:   "auto",
			Status:         "offline",
			Attributes:     []byte("{}"),
		}
		require.NoError(t, devices.Create(ctx, dev))
	}
	_, _ = db.ExecContext(ctx, `DELETE FROM unknown_devices WHERE unique_id = $1`, "999999999999999")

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

	resolver := session.NewCachedDeviceResolver(repositories.NewDeviceResolverRepo(db), rdb, nil, time.Minute, time.Minute)
	resolver.StartInvalidationSubscriber(ctx)
	sessMgr := session.NewSessionManager(resolver)
	unknownRec := session.NewUnknownDeviceRecorder(true, 5000, repositories.NewUnknownDeviceRepo(db), nil)
	sink := &e2eCaptureSink{}

	reg := protocol.NewRegistry()
	require.NoError(t, register.RegisterAll(reg, cfg))

	mgr := server.NewManager(cfg, nil, reg, sessMgr, sink, unknownRec, server.NewMetrics())
	require.NoError(t, mgr.Start(ctx))
	defer func() { _ = mgr.Stop(context.Background()) }()

	// 1. OsmAnd GET + POST JSON
	osmandAddr := mgr.ListenerAddr("osmand")
	resp, err := http.Get("http://" + osmandAddr + "/?id=860000000000001&lat=13.0827&lon=80.2707&timestamp=1798452000&speed=24.3&bearing=180")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	_ = resp.Body.Close()

	resp, err = http.Post("http://"+osmandAddr+"/", "application/json",
		bytes.NewBufferString(`{"device_id":"860000000000001","location":{"timestamp":"2026-12-28T10:00:00Z","coords":{"latitude":13.0827,"longitude":80.2707,"speed":12.5,"heading":180},"battery":{"level":0.87}}}`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	_ = resp.Body.Close()

	// 2. GT06 login -> fragmented location -> heartbeat
	gtConn, err := net.DialTimeout("tcp", mgr.ListenerAddr("gt06"), 2*time.Second)
	require.NoError(t, err)
	defer func() { _ = gtConn.Close() }()
	_, err = gtConn.Write(mustDecodeHex(t, "78780D01086000000000000100018CA60D0A"))
	require.NoError(t, err)
	ack := make([]byte, 10)
	_, err = io.ReadFull(gtConn, ack)
	require.NoError(t, err)
	assert.Equal(t, mustDecodeHex(t, "787805010001D9DC0D0A"), ack)

	loc := mustDecodeHex(t, "78781F121A0C1C0A0000CA016753BC089CB35C2D1CB40194281A2B00123400026A6C0D0A")
	for i := 0; i < len(loc); i += 3 {
		end := min(i+3, len(loc))
		_, err = gtConn.Write(loc[i:end])
		require.NoError(t, err)
	}
	_, err = io.ReadFull(gtConn, ack)
	require.NoError(t, err)
	assert.Equal(t, mustDecodeHex(t, "78780512000281B60D0A"), ack)

	_, err = gtConn.Write(mustDecodeHex(t, "78780A130605040002000362060D0A"))
	require.NoError(t, err)
	_, err = io.ReadFull(gtConn, ack)
	require.NoError(t, err)
	assert.Equal(t, mustDecodeHex(t, "787805130003CAE30D0A"), ack)

	// 3. Teltonika handshake + Codec 8 + Codec 8E
	telConn, err := net.DialTimeout("tcp", mgr.ListenerAddr("teltonika"), 2*time.Second)
	require.NoError(t, err)
	defer func() { _ = telConn.Close() }()
	_, err = telConn.Write(mustDecodeHex(t, "000F383630303030303030303030303031"))
	require.NoError(t, err)
	one := make([]byte, 1)
	_, err = io.ReadFull(telConn, one)
	require.NoError(t, err)
	assert.Equal(t, []byte{0x01}, one)

	telAck := make([]byte, 4)
	for _, hexFrame := range []string{
		"00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716",
		"00000000000000378E01000001A2BC17B500002FD8563807CC42F8000C005A0B003400EF0003000100EF010001004230D400000000000101810003414243010000F475",
	} {
		_, err = telConn.Write(mustDecodeHex(t, hexFrame))
		require.NoError(t, err)
		_, err = io.ReadFull(telConn, telAck)
		require.NoError(t, err)
		assert.Equal(t, []byte{0, 0, 0, 1}, telAck)
	}

	// 4. H02 TCP + UDP
	hTCP, err := net.DialTimeout("tcp", mgr.ListenerAddr("h02"), 2*time.Second)
	require.NoError(t, err)
	defer func() { _ = hTCP.Close() }()
	_, err = hTCP.Write([]byte("*HQ,356123456789012,V1,100000,A,1304.9620,N,08016.2420,E,025.00,180,281226,FFFFFBFF#"))
	require.NoError(t, err)

	hUDP, err := net.DialTimeout("udp", mgr.ListenerAddr("h02-udp"), 2*time.Second)
	require.NoError(t, err)
	defer func() { _ = hUDP.Close() }()
	_, err = hUDP.Write(mustDecodeHex(t, "2435612345671000002812261304962005080162420E025180FFFFFBFF000000"))
	require.NoError(t, err)

	require.Eventually(t, func() bool { return sink.Depth() >= 7 }, 2*time.Second, 20*time.Millisecond)

	// 5. Unknown IMEI captured in unknown_devices
	unkConn, err := net.DialTimeout("tcp", mgr.ListenerAddr("gt06"), 2*time.Second)
	require.NoError(t, err)
	unkLogin := gt06.BuildFrame(false, 0x01, mustDecodeHex(t, "0999999999999999"), 1)
	_, err = unkConn.Write(unkLogin)
	require.NoError(t, err)
	_ = unkConn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	_, _ = unkConn.Read(make([]byte, 16))
	_ = unkConn.Close()
	require.NoError(t, unknownRec.Close(context.Background()))
	var proto string
	err = db.QueryRowContext(ctx, `SELECT protocol FROM unknown_devices WHERE unique_id = $1`, "999999999999999").Scan(&proto)
	require.NoError(t, err)
	assert.Equal(t, "gt06", proto)

	// 6. Backpressure: OsmAnd 503 & Teltonika suppresses ACK
	sink.full.Store(true)
	resp, err = http.Get("http://" + osmandAddr + "/?id=860000000000001&lat=13.0827&lon=80.2707&timestamp=1798452000&speed=10")
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	_ = resp.Body.Close()

	_, err = telConn.Write(mustDecodeHex(t, "00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716"))
	require.NoError(t, err)
	_ = telConn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	n, _ := telConn.Read(telAck)
	assert.Zero(t, n)
}
