package metrics

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRegistry_RenderAndAuth(t *testing.T) {
	reg := NewRegistry()
	reg.SetProtocolSnapshot("gt06", 3, 100, 1, 0, 99)
	reg.SetPipelineCounters(100, 5, 95, 2, 1, 10, 0, 95)
	reg.IncAlertsEmitted()
	reg.IncCommandsSent()

	out := reg.Render()
	assert.Contains(t, out, `traccar_ingest_connections_active{protocol="gt06"} 3`)
	assert.Contains(t, out, `traccar_pipeline_persisted_total 95`)
	assert.Contains(t, out, `traccar_alerts_emitted_total 1`)
	assert.Contains(t, out, `traccar_commands_sent_total 1`)

	// Production without token refuses access
	prodNoTok := reg.Handler("", true)
	rr := httptest.NewRecorder()
	prodNoTok.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	assert.Equal(t, http.StatusForbidden, rr.Code)

	// Token mismatch -> 401
	protected := reg.Handler("secret-token-123", true)
	rr = httptest.NewRecorder()
	protected.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	assert.Equal(t, http.StatusUnauthorized, rr.Code)

	// Token match -> 200
	rr = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer secret-token-123")
	protected.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Contains(t, rr.Body.String(), "traccar_uptime_seconds")
}
