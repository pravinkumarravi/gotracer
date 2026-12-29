package notifiers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrSSRFBlocked indicates a webhook target resolved to a prohibited IP range.
var ErrSSRFBlocked = errors.New("webhook target address blocked by SSRF guard")

// WebhookNotifier delivers HMAC-SHA256-signed HTTP POST webhooks with SSRF protection
// and bounded exponential backoff retries.
type WebhookNotifier struct {
	timeout      time.Duration
	maxRetries   int
	allowPrivate []netip.Prefix
	resolver     func(ctx context.Context, host string) ([]netip.Addr, error)
}

func NewWebhookNotifier(timeout time.Duration, maxRetries int, allowPrivateCIDRs []string) *WebhookNotifier {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if maxRetries < 0 {
		maxRetries = 3
	}
	prefixes := make([]netip.Prefix, 0, len(allowPrivateCIDRs))
	for _, raw := range allowPrivateCIDRs {
		if p, err := netip.ParsePrefix(strings.TrimSpace(raw)); err == nil {
			prefixes = append(prefixes, p)
		}
	}
	return &WebhookNotifier{
		timeout:      timeout,
		maxRetries:   maxRetries,
		allowPrivate: prefixes,
		resolver: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
	}
}

func (n *WebhookNotifier) Channel() string { return "webhook" }

// ValidateTarget resolves host IPs and rejects loopback, RFC1918, link-local (incl. 169.254.169.254),
// multicast, and unspecified addresses unless explicitly listed in allowPrivate.
func (n *WebhookNotifier) ValidateTarget(ctx context.Context, rawURL string) (netip.Addr, *url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return netip.Addr{}, nil, fmt.Errorf("invalid webhook url")
	}

	host := u.Hostname()
	var ips []netip.Addr
	if literal, parseErr := netip.ParseAddr(host); parseErr == nil {
		ips = []netip.Addr{literal}
	} else {
		ips, err = n.resolver(ctx, host)
		if err != nil || len(ips) == 0 {
			return netip.Addr{}, nil, fmt.Errorf("resolve webhook host: %w", err)
		}
	}

	var chosen netip.Addr
	for _, rawIP := range ips {
		ip := rawIP.Unmap()
		if n.isAllowed(ip) {
			if !chosen.IsValid() {
				chosen = ip
			}
			continue
		}
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return netip.Addr{}, nil, fmt.Errorf("%w: %s", ErrSSRFBlocked, ip.String())
		}
		if !chosen.IsValid() {
			chosen = ip
		}
	}
	if !chosen.IsValid() {
		return netip.Addr{}, nil, ErrSSRFBlocked
	}
	return chosen, u, nil
}

func (n *WebhookNotifier) isAllowed(ip netip.Addr) bool {
	for _, p := range n.allowPrivate {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// SignPayload returns the X-Traccar-Signature-256 header value for timestamp + "." + body.
func SignPayload(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func (n *WebhookNotifier) Send(ctx context.Context, payload AlertPayload) Result {
	pinnedIP, u, err := n.ValidateTarget(ctx, payload.WebhookURL)
	if err != nil {
		return Result{Err: err}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{Err: err}
	}

	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	pinnedAddr := net.JoinHostPort(pinnedIP.String(), port)

	dialer := &net.Dialer{Timeout: n.timeout}
	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(dialCtx, network, pinnedAddr)
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout:   n.timeout,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse // prevent redirect-based SSRF bypass
		},
	}

	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	var lastRes Result
	for attempt := 0; attempt <= n.maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<(attempt-1)) * 200 * time.Millisecond
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return Result{Err: ctx.Err()}
			case <-timer.C:
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
		if err != nil {
			return Result{Err: err}
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "TraccarGo-Webhook/1.0")
		req.Header.Set("X-Traccar-Timestamp", ts)
		if payload.WebhookSecret != "" {
			req.Header.Set("X-Traccar-Signature-256", SignPayload(payload.WebhookSecret, ts, body))
		}

		resp, err := client.Do(req)
		if err != nil {
			lastRes = Result{Err: err}
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		code := resp.StatusCode
		if code >= 200 && code < 300 {
			return Result{StatusCode: &code}
		}
		lastRes = Result{StatusCode: &code, Err: fmt.Errorf("webhook returned status %d", code)}
		if code >= 400 && code < 500 && code != http.StatusTooManyRequests {
			return lastRes
		}
	}
	return lastRes
}
