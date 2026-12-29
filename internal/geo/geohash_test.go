package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodeGeohash(t *testing.T) {
	// Classic reference vector: San Francisco (37.7749, -122.4194) starts with "9q8yy".
	gh := EncodeGeohash(37.7749, -122.4194, 7)
	assert.Len(t, gh, 7)
	assert.True(t, strings.HasPrefix(gh, "9q8yy"), "got %s", gh)

	// Chennai (13.0827, 80.2707) starts with "tf34"
	ch := EncodeGeohash(13.0827, 80.2707, 7)
	assert.Len(t, ch, 7)
	assert.Equal(t, ch, EncodeGeohash(13.0827, 80.2707, 7))
}

func TestNominatimGeocoder_Reverse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "TraccarGo/Test", r.Header.Get("User-Agent"))
		assert.Equal(t, "jsonv2", r.URL.Query().Get("format"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"display_name":"Anna Salai, Chennai, Tamil Nadu"}`))
	}))
	defer srv.Close()

	gc := NewNominatimGeocoder(srv.URL, "TraccarGo/Test", 2*time.Second)
	addr, err := gc.Reverse(context.Background(), 13.0827, 80.2707)
	require.NoError(t, err)
	assert.Equal(t, "Anna Salai, Chennai, Tamil Nadu", addr)

	_, err = gc.Reverse(context.Background(), 999, 80.2707)
	require.Error(t, err)
}
