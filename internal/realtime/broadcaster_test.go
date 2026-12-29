package realtime

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sentMsg struct {
	channel string
	event   string
	payload any
}

type fakePublisher struct {
	mu   sync.Mutex
	msgs []sentMsg
}

func (f *fakePublisher) PublishPrivate(_ context.Context, channel, event string, payload any) error {
	f.mu.Lock()
	f.msgs = append(f.msgs, sentMsg{channel: channel, event: event, payload: payload})
	f.mu.Unlock()
	return nil
}

type fakeGroups struct {
	chains map[uuid.UUID][]uuid.UUID
}

func (g fakeGroups) DeviceGroupChain(_ context.Context, _, deviceID uuid.UUID) ([]uuid.UUID, error) {
	return g.chains[deviceID], nil
}

func TestBroadcaster_CoalescesAndScopesByOrgAndGroup(t *testing.T) {
	orgA := uuid.New()
	orgB := uuid.New()
	devA := uuid.New()
	devB := uuid.New()
	grpA := uuid.New()

	pub := &fakePublisher{}
	b := NewBroadcaster(nil, "", "", 250*time.Millisecond, pub, fakeGroups{
		chains: map[uuid.UUID][]uuid.UUID{devA: {grpA}},
	}, nil)

	t1 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Second)

	// Send 2 rapid updates for devA + 1 older replay + 1 update for orgB devB
	b.IngestPosition(PositionUpdate{DeviceID: devA, OrganizationID: orgA, FixTime: t1, Latitude: 13.0, Longitude: 80.0})
	b.IngestPosition(PositionUpdate{DeviceID: devA, OrganizationID: orgA, FixTime: t2, Latitude: 13.1, Longitude: 80.1})
	b.IngestPosition(PositionUpdate{DeviceID: devA, OrganizationID: orgA, FixTime: t1, Latitude: 12.9, Longitude: 79.9}) // older replay ignored
	b.IngestPosition(PositionUpdate{DeviceID: devB, OrganizationID: orgB, FixTime: t2, Latitude: 17.3, Longitude: 78.4})

	flushed := b.Flush(context.Background())
	assert.Equal(t, 2, flushed)

	// Expect orgA channel, orgB channel, and grpA channel (NOT orgB inside orgA or grpA).
	channels := make(map[string][]PositionUpdate)
	for _, m := range pub.msgs {
		batch := m.payload.(map[string]any)["positions"].([]PositionUpdate)
		channels[m.channel] = batch
	}
	require.Len(t, channels["org."+orgA.String()+".positions"], 1)
	assert.Equal(t, 13.1, channels["org."+orgA.String()+".positions"][0].Latitude)
	require.Len(t, channels["group."+grpA.String()+".positions"], 1)
	assert.Equal(t, devA, channels["group."+grpA.String()+".positions"][0].DeviceID)
	require.Len(t, channels["org."+orgB.String()+".positions"], 1)
	assert.Equal(t, devB, channels["org."+orgB.String()+".positions"][0].DeviceID)
	assert.Empty(t, channels["group."+uuid.NewString()+".positions"])
}
