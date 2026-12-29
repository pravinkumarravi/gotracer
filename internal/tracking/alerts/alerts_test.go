package alerts

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/alerts/notifiers"
	"app/internal/tracking/pipeline"
)

type fakeNotifier struct {
	mu    sync.Mutex
	calls []notifiers.AlertPayload
}

func (f *fakeNotifier) Channel() string { return "web" }
func (f *fakeNotifier) Send(_ context.Context, p notifiers.AlertPayload) notifiers.Result {
	f.mu.Lock()
	f.calls = append(f.calls, p)
	f.mu.Unlock()
	return notifiers.Result{}
}

type fakeAlertStore struct {
	rules      []Rule
	devGroups  []uuid.UUID
	deliveries []string
	nextID     int64
}

func (s *fakeAlertStore) ListActiveRules(_ context.Context, _ uuid.UUID, evType string) ([]Rule, error) {
	var out []Rule
	for _, r := range s.rules {
		if r.Enabled && r.Type == evType {
			out = append(out, r)
		}
	}
	return out, nil
}
func (s *fakeAlertStore) InsertEvent(_ context.Context, _ pipeline.TransitionEvent) (int64, bool, error) {
	s.nextID++
	return s.nextID, true, nil
}
func (s *fakeAlertStore) RecordDelivery(_ context.Context, _ uuid.UUID, _ int64, _ uuid.UUID, _, status, _ string, _ *int) error {
	s.deliveries = append(s.deliveries, status)
	return nil
}
func (s *fakeAlertStore) LookupDeviceNameAndGroups(_ context.Context, _, _ uuid.UUID) (string, []uuid.UUID, *float64, error) {
	return "Truck-01", s.devGroups, nil, nil
}

type fakeOfflineStore struct {
	devices []OfflineDevice
}

func (f fakeOfflineStore) MarkOfflineDevices(_ context.Context, _ time.Time) ([]OfflineDevice, error) {
	return f.devices, nil
}

type fakeMaintStore struct {
	items []MaintenanceAssignment
}

func (f fakeMaintStore) ListDeviceMaintenances(_ context.Context, _, _ uuid.UUID) ([]MaintenanceAssignment, error) {
	return f.items, nil
}

func TestSecretBox_RoundTrip(t *testing.T) {
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	box, err := NewSecretBox(base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)

	enc, err := box.Encrypt("super-secret-value")
	require.NoError(t, err)
	assert.NotContains(t, enc, "super-secret-value")

	dec, err := box.Decrypt(enc)
	require.NoError(t, err)
	assert.Equal(t, "super-secret-value", dec)
}

func TestCalendarActive(t *testing.T) {
	ical := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:20261228T090000Z\r\nDTEND:20261228T170000Z\r\nRRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR\r\nEND:VEVENT\r\nEND:VCALENDAR"
	assert.True(t, IsCalendarActive("", time.Now()))
	// 2026-12-28 is Monday
	assert.True(t, IsCalendarActive(ical, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)))
	assert.False(t, IsCalendarActive(ical, time.Date(2026, 12, 28, 20, 0, 0, 0, time.UTC)))
	assert.False(t, IsCalendarActive(ical, time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))) // Saturday
}

func TestEngine_CooldownAndOfflineAndMaintenance(t *testing.T) {
	orgID := uuid.New()
	devID := uuid.New()
	fn := &fakeNotifier{}
	store := &fakeAlertStore{
		rules: []Rule{
			{ID: uuid.New(), OrganizationID: orgID, Name: "Alarm Web", Type: "alarm", Enabled: true, Channels: []string{"web"}, CooldownSeconds: 300},
			{ID: uuid.New(), OrganizationID: orgID, Name: "Offline Web", Type: "deviceOffline", Enabled: true, Channels: []string{"web"}, CooldownSeconds: 300},
		},
	}
	eng := NewEngine(store, NewCooldownLimiter(nil, 5*time.Minute), nil, fn)

	// Two rapid alarms for same device -> cooldown suppresses second delivery.
	ev := pipeline.TransitionEvent{OrganizationID: orgID, DeviceID: devID, Type: "alarm", EventTime: time.Now().UTC()}
	require.NoError(t, eng.HandleEvent(context.Background(), ev))
	require.NoError(t, eng.HandleEvent(context.Background(), ev))
	assert.Len(t, fn.calls, 1)

	// Offline sweep emits deviceOffline.
	sweeper := NewOfflineSweeper(fakeOfflineStore{devices: []OfflineDevice{{OrganizationID: orgID, DeviceID: devID, LastUpdate: time.Now().Add(-10 * time.Minute)}}}, eng, time.Minute, 5*time.Minute, nil)
	n, err := sweeper.RunOnce(context.Background(), time.Now().UTC())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Len(t, fn.calls, 2)

	// Maintenance crossing 10,000m threshold emits maintenance event.
	evs := EvaluateMaintenance(
		context.Background(),
		fakeMaintStore{items: []MaintenanceAssignment{{MaintenanceID: uuid.New(), OrganizationID: orgID, DeviceID: devID, Name: "Oil Change", Type: "totalDistance", StartValue: 0, PeriodValue: 10000}}},
		map[string]any{"totalDistance": 9800.0},
		map[string]any{"totalDistance": 10200.0},
		orgID, devID, 99, time.Now().UTC(),
	)
	require.Len(t, evs, 1)
	assert.Equal(t, "maintenance", evs[0].Type)
}
