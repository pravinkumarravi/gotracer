package osmand

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"testing"
	"time"

	"app/internal/geo"
	"app/internal/tracking/protocol"
)

func FuzzOsmAndDecodeHTTP(f *testing.F) {
	f.Add("id=860000000000001&lat=13.0827&lon=80.2707&timestamp=1798452000&speed=24.3&bearing=180&batt=87", "", "application/x-www-form-urlencoded")
	f.Add("", `{"device_id":"860000000000001","location":{"timestamp":"2026-12-28T10:00:00Z","coords":{"latitude":13.0827,"longitude":80.2707,"speed":12.5,"heading":180},"battery":{"level":0.87}}}`, "application/json")
	f.Add("id=abc&lat=NaN&lon=Inf", "", "")

	p := New(5055, 65536, false, "")
	f.Fuzz(func(t *testing.T, rawQuery, rawBody, contentType string) {
		q, _ := url.ParseQuery(rawQuery)
		res, err := p.DecodeHTTP(context.Background(), newFakeSession(), protocol.HTTPRequestData{
			Method:  http.MethodPost,
			Query:   q,
			Headers: http.Header{"Content-Type": {contentType}},
			Body:    []byte(rawBody),
		})
		if err != nil {
			return
		}
		for _, pos := range res.Positions {
			if pos.Valid {
				if err := geo.ValidateLatLon(pos.Latitude, pos.Longitude); err != nil {
					t.Fatalf("invalid lat/lon on valid pos: %v", err)
				}
			}
			if math.IsNaN(pos.SpeedKPH) || math.IsInf(pos.SpeedKPH, 0) || pos.SpeedKPH < 0 {
				t.Fatalf("invalid speed: %v", pos.SpeedKPH)
			}
			if pos.Course < 0 || pos.Course >= 360 {
				t.Fatalf("invalid course: %v", pos.Course)
			}
			if pos.FixTime.Location() != time.UTC {
				t.Fatalf("non-UTC fix time: %v", pos.FixTime.Location())
			}
			if _, err := json.Marshal(pos.Attributes); err != nil {
				t.Fatalf("attributes failed JSON marshal: %v", err)
			}
		}
	})
}
