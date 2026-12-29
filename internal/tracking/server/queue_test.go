package server_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"app/internal/tracking/protocol"
	"app/internal/tracking/server"
)

func TestBufferedSink_DropNewestAndConcurrentClose(t *testing.T) {
	block := make(chan struct{})
	metrics := server.NewMetrics()
	sink := server.NewBufferedSink(1, "drop_newest", 50*time.Millisecond, func(context.Context, protocol.RawPosition) error {
		<-block
		return nil
	}, metrics, nil)

	// Fill worker + buffer.
	_ = sink.Enqueue(context.Background(), protocol.RawPosition{Protocol: "test"})
	_ = sink.Enqueue(context.Background(), protocol.RawPosition{Protocol: "test"})
	err := sink.Enqueue(context.Background(), protocol.RawPosition{Protocol: "test"})
	assert.ErrorIs(t, err, protocol.ErrQueueFull)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				_ = sink.Enqueue(context.Background(), protocol.RawPosition{Protocol: "test"})
			}
		}()
	}

	close(block)
	require.NoError(t, sink.Close(context.Background()))
	wg.Wait()
	assert.Greater(t, sink.Dropped(), int64(0))
}

func TestBufferedSink_BlockWithTimeout(t *testing.T) {
	block := make(chan struct{})
	sink := server.NewBufferedSink(1, "block_with_timeout", 30*time.Millisecond, func(context.Context, protocol.RawPosition) error {
		<-block
		return nil
	}, nil, nil)

	_ = sink.Enqueue(context.Background(), protocol.RawPosition{Protocol: "test"})
	_ = sink.Enqueue(context.Background(), protocol.RawPosition{Protocol: "test"})
	err := sink.Enqueue(context.Background(), protocol.RawPosition{Protocol: "test"})
	assert.ErrorIs(t, err, protocol.ErrQueueFull)

	close(block)
	require.NoError(t, sink.Close(context.Background()))
}
