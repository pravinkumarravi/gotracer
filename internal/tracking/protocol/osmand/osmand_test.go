package osmand

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
)

type fakeSession struct {
	dev     protocol.DeviceIdentity
	bound   bool
	bindErr error
	state   map[string]any
}

func newFakeSession() *fakeSession {
	return &fakeSession{
		dev: protocol.DeviceIdentity{
			ID:             uuid.New(),
			OrganizationID: uuid.New(),
			UniqueID:       "860000000000001",
		},
		state: make(map[string]any),
	}
}

func (s *fakeSession) SessionID() string                          { return "test-sess" }
func (s *fakeSession) RemoteIP() string                           { return "127.0.0.1" }
func (s *fakeSession) Protocol() string                           { return ProtocolName }
func (s *fakeSession) Transport() protocol.Transport              { return protocol.TransportHTTP }
func (s *fakeSession) GetDevice() (protocol.DeviceIdentity, bool) { return s.dev, s.bound }
func (s *fakeSession) BindDevice(_ context.Context, uid string) (protocol.DeviceIdentity, error) {
	if s.bindErr != nil {
		return protocol.DeviceIdentity{}, s.bindErr
	}
	s.dev.UniqueID = uid
	s.bound = true
	return s.dev, nil
}
func (s *fakeSession) GetState(k string) (any, bool) { v, ok := s.state[k]; return v, ok }
func (s *fakeSession) SetState(k string, v any)      { s.state[k] = v }
func (s *fakeSession) DeleteState(k string)          { delete(s.state, k) }

func TestDecodeHTTP_QueryFixture(t *testing.T) {
	p := New(5055, 65536, false, "")
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }

	res, err := p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Method: http.MethodGet,
		Query: map[string][]string{
			"id":        {"860000000000001"},
			"lat":       {"13.0827"},
			"lon":       {"80.2707"},
			"timestamp": {"1798452000"},
			"hdop":      {"1.2"},
			"altitude":  {"12"},
			"speed":     {"24.3"},
			"bearing":   {"180"},
			"batt":      {"87"},
			"ignition":  {"true"},
		},
		RemoteIP: "10.0.0.1",
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, res.HTTPStatus)
	assert.Equal(t, []byte("OK"), res.Response)
	assert.True(t, res.EnqueueFirst)
	require.Len(t, res.Positions, 1)

	pos := res.Positions[0]
	assert.Equal(t, "860000000000001", pos.UniqueID)
	assert.Equal(t, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), pos.FixTime)
	assert.InDelta(t, 13.0827, pos.Latitude, 1e-6)
	assert.InDelta(t, 80.2707, pos.Longitude, 1e-6)
	assert.InDelta(t, 45.0036, pos.SpeedKPH, 1e-4)
	assert.Equal(t, 180.0, pos.Course)
	assert.Equal(t, 12.0, pos.AltitudeM)
	assert.Equal(t, 87.0, pos.Attributes["batteryLevel"])
	assert.Equal(t, true, pos.Attributes["ignition"])
	assert.Equal(t, 1.2, pos.Attributes["hdop"])
	assert.True(t, pos.Valid)
}

func TestDecodeHTTP_FormPOSTAndTimestampVariants(t *testing.T) {
	p := New(5055, 65536, false, "")
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }

	// Millisecond timestamp + form POST
	res, err := p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Method:  http.MethodPost,
		Headers: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}},
		Body:    []byte("deviceid=860000000000002&lat=13.0827&lon=80.2707&timestamp=1798452000000&speed=10&heading=-90"),
	})
	require.NoError(t, err)
	require.Len(t, res.Positions, 1)
	assert.Equal(t, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), res.Positions[0].FixTime)
	assert.Equal(t, 270.0, res.Positions[0].Course)
	assert.InDelta(t, 18.52, res.Positions[0].SpeedKPH, 1e-4)

	// ISO-8601 timestamp
	res, err = p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Method: http.MethodGet,
		Query: map[string][]string{
			"id":        {"860000000000002"},
			"lat":       {"13.0827"},
			"lon":       {"80.2707"},
			"timestamp": {"2026-12-28T10:00:00.000Z"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), res.Positions[0].FixTime)
}

func TestDecodeHTTP_ModernJSONFixture(t *testing.T) {
	p := New(5055, 65536, false, "")
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }

	body := `{
		"device_id": "860000000000001",
		"location": {
			"timestamp": "2026-12-28T10:00:00.000Z",
			"coords": { "latitude": 13.0827, "longitude": 80.2707, "accuracy": 8.5, "speed": 12.5, "heading": 180.0, "altitude": 12.0 },
			"is_moving": true,
			"battery": { "level": 0.87, "is_charging": false }
		}
	}`
	res, err := p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Method:  http.MethodPost,
		Headers: http.Header{"Content-Type": {"application/json"}},
		Body:    []byte(body),
	})
	require.NoError(t, err)
	assert.True(t, res.EnqueueFirst)
	require.Len(t, res.Positions, 1)
	pos := res.Positions[0]
	assert.InDelta(t, 45.0, pos.SpeedKPH, 1e-6)
	assert.InDelta(t, 87.0, pos.Attributes["batteryLevel"], 1e-6)
	assert.Equal(t, true, pos.Attributes["motion"])
	assert.Equal(t, false, pos.Attributes["charge"])
	require.NotNil(t, pos.AccuracyM)
	assert.Equal(t, 8.5, *pos.AccuracyM)

	// Negative speed (-1 = unknown) becomes 0
	bodyNeg := `{"device_id":"860000000000001","location":{"timestamp":"2026-12-28T10:00:00Z","coords":{"latitude":13.0827,"longitude":80.2707,"speed":-1},"battery":{"level":1.5}}}`
	res, err = p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Method:  http.MethodPost,
		Headers: http.Header{"Content-Type": {"application/json"}},
		Body:    []byte(bodyNeg),
	})
	require.NoError(t, err)
	assert.Equal(t, 0.0, res.Positions[0].SpeedKPH)
	assert.Equal(t, 100.0, res.Positions[0].Attributes["batteryLevel"])
}

func TestDecodeHTTP_SecretAndValidation(t *testing.T) {
	secret := "super-secret-token-12345"
	p := New(5055, 65536, true, secret)
	p.nowFunc = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }

	// Missing secret -> 401
	res, err := p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Query: map[string][]string{"id": {"860000000000001"}, "lat": {"13"}, "lon": {"80"}},
	})
	require.Error(t, err)
	assert.Equal(t, http.StatusUnauthorized, res.HTTPStatus)

	// Wrong secret -> 401
	res, err = p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Headers: http.Header{"X-OsmAnd-Secret": {"wrong"}},
		Query:   map[string][]string{"id": {"860000000000001"}, "lat": {"13"}, "lon": {"80"}},
	})
	require.Error(t, err)
	assert.Equal(t, http.StatusUnauthorized, res.HTTPStatus)

	// Header match -> 200
	res, err = p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Headers: http.Header{"X-OsmAnd-Secret": {secret}},
		Query:   map[string][]string{"id": {"860000000000001"}, "lat": {"13"}, "lon": {"80"}},
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, res.HTTPStatus)

	// Query fallback match -> 200
	res, err = p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Query: map[string][]string{"id": {"860000000000001"}, "lat": {"13"}, "lon": {"80"}, "secret": {secret}},
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, res.HTTPStatus)

	// Invalid lat & huge extra attrs
	pOpen := New(5055, 65536, false, "")
	_, err = pOpen.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Query: map[string][]string{"id": {"860000000000001"}, "lat": {"95"}, "lon": {"80"}},
	})
	require.Error(t, err)

	_, err = pOpen.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
		Query: map[string][]string{"lat": {"13"}, "lon": {"80"}},
	})
	require.Error(t, err)

	q := map[string][]string{"id": {"860000000000001"}, "lat": {"13"}, "lon": {"80"}}
	for i := range 100 {
		q[fmt.Sprintf("extra_%d", i)] = []string{"val"}
	}
	res, err = pOpen.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{Query: q})
	require.NoError(t, err)
	assert.LessOrEqual(t, len(res.Positions[0].Attributes), 64)
	_, err = json.Marshal(res.Positions[0].Attributes)
	require.NoError(t, err)
}
