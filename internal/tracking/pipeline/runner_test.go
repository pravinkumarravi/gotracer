package pipeline

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
)

type memBatchWriter struct {
	nextID atomic.Int64
	mu     sync.Mutex
	seen   map[uuid.UUID][]time.Time
	total  atomic.Int64
}

func newMemBatchWriter() *memBatchWriter {
	return &memBatchWriter{seen: make(map[uuid.UUID][]time.Time)}
}

func (w *memBatchWriter) WriteBatch(_ context.Context, items []EnrichedPosition) (map[int]int64, int64, error) {
	ids := make(map[int]int64, len(items))
	w.mu.Lock()
	for i, p := range items {
		id := w.nextID.Add(1)
		ids[i] = id
		w.seen[p.DeviceID] = append(w.seen[p.DeviceID], p.FixTime)
	}
	w.mu.Unlock()
	w.total.Add(int64(len(items)))
	return ids, 0, nil
}

func TestRunner_FIFOPerDeviceAnd10kLoad(t *testing.T) {
	const (
		numDevices = 100
		perDevice  = 100 // 10,000 positions total
	)

	writer := newMemBatchWriter()
	runner := NewRunner(
		RunnerConfig{
			Workers:         4,
			QueueSize:       16384,
			BatchSize:       128,
			BatchMaxWait:    25 * time.Millisecond,
			FutureSkew:      24 * time.Hour,
			MaxJumpSpeedKPH: 400,
			MotionSpeedKPH:  2,
			MotionStopDelay: 60 * time.Second,
			HoursMaxGap:     6 * time.Hour,
			Filter:          FilterConfig{Enabled: true, Zero: true, Duplicate: true},
		},
		nil, writer, nil, nil, nil, nil, nil, nil, nil,
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner.Start(ctx)

	orgID := uuid.New()
	base := time.Now().UTC().Add(-time.Hour)
	devices := make([]uuid.UUID, numDevices)
	for i := range devices {
		devices[i] = uuid.New()
	}

	for d, devID := range devices {
		for s := range perDevice {
			pos := protocol.RawPosition{
				OrganizationID: orgID,
				DeviceID:       devID,
				UniqueID:       "dev",
				Protocol:       "teltonika",
				FixTime:        base.Add(time.Duration(s) * time.Second),
				Valid:          true,
				Latitude:       13.0827 + float64(d)*0.001 + float64(s)*0.0001,
				Longitude:      80.2707 + float64(s)*0.0001,
				SpeedKPH:       45,
				Attributes:     map[string]any{"ignition": true},
			}
			for {
				if err := runner.Enqueue(ctx, pos); err == nil {
					break
				}
				time.Sleep(time.Millisecond)
			}
		}
	}

	closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer closeCancel()
	require.NoError(t, runner.Close(closeCtx))

	assert.Equal(t, int64(numDevices*perDevice), writer.total.Load())

	// Verify strict per-device FIFO ordering.
	writer.mu.Lock()
	defer writer.mu.Unlock()
	for _, devID := range devices {
		times := writer.seen[devID]
		require.Len(t, times, perDevice)
		for i := 1; i < len(times); i++ {
			assert.True(t, !times[i].Before(times[i-1]), "device %s out of FIFO order at %d", devID, i)
		}
	}
}
