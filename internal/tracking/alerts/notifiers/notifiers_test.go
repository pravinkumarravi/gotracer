package notifiers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWebhookNotifier_SSRFBlocksMetadataAndPrivate(t *testing.T) {
	n := NewWebhookNotifier(2*time.Second, 0, nil)

	for _, blocked := range []string{
		"http://127.0.0.1:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/internal",
		"http://192.168.1.10/hook",
		"http://0.0.0.0/hook",
		"file:///etc/passwd",
	} {
		res := n.Send(context.Background(), AlertPayload{WebhookURL: blocked})
		require.Error(t, res.Err, "expected %s to be blocked", blocked)
		if blocked != "file:///etc/passwd" {
			assert.ErrorIs(t, res.Err, ErrSSRFBlocked, "expected SSRF error for %s", blocked)
		}
	}
}

func TestWebhookNotifier_HMACSignatureAndAllowlist(t *testing.T) {
	var (
		gotSig  string
		gotTS   string
		gotBody []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Traccar-Signature-256")
		gotTS = r.Header.Get("X-Traccar-Timestamp")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	secret := "my-webhook-secret"
	n := NewWebhookNotifier(2*time.Second, 0, []string{"127.0.0.1/32"})
	res := n.Send(context.Background(), AlertPayload{
		EventID:        42,
		OrganizationID: uuid.New(),
		RuleID:         uuid.New(),
		RuleName:       "SOS Rule",
		DeviceID:       uuid.New(),
		Type:           "alarm",
		EventTime:      time.Now().UTC(),
		WebhookURL:     srv.URL,
		WebhookSecret:  secret,
	})
	require.NoError(t, res.Err)
	require.NotNil(t, res.StatusCode)
	assert.Equal(t, http.StatusOK, *res.StatusCode)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(gotTS + "."))
	mac.Write(gotBody)
	assert.Equal(t, "sha256="+hex.EncodeToString(mac.Sum(nil)), gotSig)
}
