package commands

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/gt06"
)

type fakeSender struct {
	sent [][]byte
	err  error
}

func (f *fakeSender) SendToDevice(_ uuid.UUID, data []byte) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, data)
	return nil
}

type fakeCmdStore struct {
	statuses []string
	events   []string
	stale    []Command
}

func (s *fakeCmdStore) MarkSent(_ context.Context, _, _ uuid.UUID) error {
	s.statuses = append(s.statuses, "sent")
	return nil
}
func (s *fakeCmdStore) MarkFailed(_ context.Context, _, _ uuid.UUID, _ string) error {
	s.statuses = append(s.statuses, "failed")
	return nil
}
func (s *fakeCmdStore) ExpireStale(_ context.Context, _ time.Time) ([]Command, error) {
	return s.stale, nil
}
func (s *fakeCmdStore) RecordCommandResultEvent(_ context.Context, _ Command, status, _ string) error {
	s.events = append(s.events, status)
	return nil
}

func TestDispatcher_EncodeSendAndExpire(t *testing.T) {
	reg := protocol.NewRegistry()
	require.NoError(t, reg.Register(gt06.New(5023, 16384, 0)))

	sender := &fakeSender{}
	store := &fakeCmdStore{
		stale: []Command{{ID: uuid.New(), OrganizationID: uuid.New(), DeviceID: uuid.New(), Type: "engineStop"}},
	}
	d := NewDispatcher(reg, store, sender, nil, nil)

	err := d.Dispatch(context.Background(), Command{
		ID:             uuid.New(),
		OrganizationID: uuid.New(),
		DeviceID:       uuid.New(),
		Protocol:       "gt06",
		Type:           "engineStop",
	})
	require.NoError(t, err)
	require.Len(t, sender.sent, 1)
	assert.Contains(t, string(sender.sent[0]), "Relay,1#")
	assert.Equal(t, []string{"sent"}, store.statuses)

	n, err := d.SweepExpired(context.Background(), time.Now().UTC())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Contains(t, store.events, "expired")
}
