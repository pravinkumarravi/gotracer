package authhttp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.laravel.com/web"

	"app/authhttp"
	"app/services"
)

func TestJSONErrorEnvelope(t *testing.T) {
	httpReq := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	httpReq.Header.Set(web.RequestIDHeader, "req_test_123")
	req := web.NewRequest(httpReq)

	res := authhttp.JSONError(req, http.StatusUnprocessableEntity, "validation_failed", "Bad input", map[string][]string{
		"email": {"Invalid email"},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, res.Status)

	var env authhttp.ErrorEnvelope
	require.NoError(t, json.Unmarshal(res.Body, &env))
	assert.Equal(t, "validation_failed", env.Error.Code)
	assert.Equal(t, "Bad input", env.Error.Message)
	assert.Equal(t, "req_test_123", env.Error.RequestID)
	assert.Equal(t, []string{"Invalid email"}, env.Error.Details["email"])
}

func TestErrorFromService_Mapping(t *testing.T) {
	req := web.NewRequest(httptest.NewRequest(http.MethodPost, "/api/v1/users", nil))

	assert.Equal(t, http.StatusNotFound, authhttp.ErrorFromService(req, services.ErrNotFound).Status)
	assert.Equal(t, http.StatusForbidden, authhttp.ErrorFromService(req, services.ErrForbidden).Status)
	assert.Equal(t, http.StatusConflict, authhttp.ErrorFromService(req, services.ErrEmailTaken).Status)
	assert.Equal(t, http.StatusUnprocessableEntity, authhttp.ErrorFromService(req, services.ErrLastOwner).Status)
	assert.Equal(t, http.StatusUnprocessableEntity, authhttp.ErrorFromService(req, services.ErrGroupCycle).Status)
	assert.Equal(t, http.StatusUnauthorized, authhttp.ErrorFromService(req, services.ErrInvalidCredentials).Status)
}
