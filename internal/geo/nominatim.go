package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxGeocodeBodyBytes = 64 * 1024

// NominatimGeocoder queries a Nominatim-compatible /reverse HTTP endpoint.
type NominatimGeocoder struct {
	baseURL   string
	userAgent string
	client    *http.Client
}

// NewNominatimGeocoder constructs a bounded Nominatim HTTP reverse geocoder.
func NewNominatimGeocoder(baseURL, userAgent string, timeout time.Duration) *NominatimGeocoder {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = "TraccarGo/0.1"
	}
	return &NominatimGeocoder{
		baseURL:   strings.TrimSpace(baseURL),
		userAgent: strings.TrimSpace(userAgent),
		client:    &http.Client{Timeout: timeout},
	}
}

type nominatimResponse struct {
	DisplayName string `json:"display_name"`
}

func (g *NominatimGeocoder) Reverse(ctx context.Context, lat, lon float64) (string, error) {
	if err := ValidateLatLon(lat, lon); err != nil {
		return "", err
	}
	u, err := url.Parse(g.baseURL)
	if err != nil {
		return "", fmt.Errorf("parse geocoder url: %w", err)
	}
	q := u.Query()
	q.Set("format", "jsonv2")
	q.Set("lat", strconv.FormatFloat(lat, 'f', 6, 64))
	q.Set("lon", strconv.FormatFloat(lon, 'f', 6, 64))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", fmt.Errorf("build geocoder request: %w", err)
	}
	req.Header.Set("User-Agent", g.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := g.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("geocoder request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("geocoder returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxGeocodeBodyBytes))
	if err != nil {
		return "", fmt.Errorf("read geocoder body: %w", err)
	}
	var payload nominatimResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("decode geocoder json: %w", err)
	}
	addr := strings.TrimSpace(payload.DisplayName)
	if addr == "" {
		return "", fmt.Errorf("geocoder returned empty address")
	}
	return addr, nil
}
