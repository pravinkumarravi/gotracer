package session_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
	"app/internal/tracking/session"
)

type mapResolver struct {
	devices map[string]protocol.DeviceIdentity
	calls   int
}

func (m *mapResolver) FindByUniqueID(_ context.Context, uid string) (protocol.DeviceIdentity, bool, error) {
	m.calls++
	d, ok := m.devices[uid]
	return d, ok, nil
}

func TestSessionManager_CompareAndDeleteTakeover(t *testing.T) {
	devID := uuid.New()
	store := &mapResolver{devices: map[string]protocol.DeviceIdentity{
		"860000000000001": {ID: devID, OrganizationID: uuid.New(), UniqueID: "860000000000001"},
	}}
	res := session.NewCachedDeviceResolver(store, nil, nil, time.Minute, time.Minute)
	mgr := session.NewSessionManager(res)

	var closed1 bool
	var out2 [][]byte
	var mu sync.Mutex
	s1 := session.NewConnSession("s1", "gt06", protocol.TransportTCP, "1.1.1.1", mgr, nil, func() error {
		closed1 = true
		return nil
	})
	s2 := session.NewConnSession("s2", "gt06", protocol.TransportTCP, "1.1.1.2", mgr, func(b []byte) error {
		mu.Lock()
		out2 = append(out2, b)
		mu.Unlock()
		return nil
	}, nil)

	mgr.Register(s1)
	_, err := mgr.BindDevice(context.Background(), s1, "860000000000001")
	require.NoError(t, err)

	// Reconnect replaces s1 and closes it.
	mgr.Register(s2)
	_, err = mgr.BindDevice(context.Background(), s2, "860000000000001")
	require.NoError(t, err)
	assert.True(t, closed1, "superseded TCP socket must be closed")

	// Late Unregister from s1 must NOT evict s2!
	mgr.Unregister(s1)
	require.NoError(t, mgr.SendToDevice(context.Background(), devID, []byte("CMD")))
	assert.Len(t, out2, 1)
	assert.Equal(t, []byte("CMD"), out2[0])

	// Unknown device returns ErrDeviceNotConnected.
	assert.ErrorIs(t, mgr.SendToDevice(context.Background(), uuid.New(), []byte("X")), protocol.ErrDeviceNotConnected)
}

func TestCachedDeviceResolver_InvalidAndNegativeCache(t *testing.T) {
	store := &mapResolver{devices: map[string]protocol.DeviceIdentity{}}
	res := session.NewCachedDeviceResolver(store, nil, nil, time.Minute, time.Minute)

	_, err := res.Resolve(context.Background(), "bad;imei")
	assert.ErrorIs(t, err, protocol.ErrUnknownDevice)
	assert.Equal(t, 0, store.calls, "invalid IMEI must not hit DB")

	_, err = res.Resolve(context.Background(), "860000000000999")
	assert.ErrorIs(t, err, protocol.ErrUnknownDevice)
	assert.Equal(t, 1, store.calls)

	_, err = res.Resolve(context.Background(), "860000000000999")
	assert.ErrorIs(t, err, protocol.ErrUnknownDevice)
	assert.Equal(t, 1, store.calls, "unknown IMEI must hit negative cache")
}

func TestSessionManager_ReapIdleUDP(t *testing.T) {
	mgr := session.NewSessionManager(nil)
	udpSess := session.NewConnSession("u1", "h02-udp", protocol.TransportUDP, "1.2.3.4", mgr, nil, nil)
	tcpSess := session.NewConnSession("t1", "h02", protocol.TransportTCP, "1.2.3.5", mgr, nil, nil)
	mgr.Register(udpSess)
	mgr.Register(tcpSess)

	time.Sleep(15 * time.Millisecond)
	reaped := mgr.ReapIdleUDP(5 * time.Millisecond)
	assert.Equal(t, 1, reaped)

	_, okUDP := mgr.GetByID("u1")
	_, okTCP := mgr.GetByID("t1")
	assert.False(t, okUDP)
	assert.True(t, okTCP)
}
