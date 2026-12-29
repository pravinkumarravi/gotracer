package h02

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"math"
	"testing"
	"time"

	"app/internal/geo"
)

func seedHex(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}

func FuzzH02FrameDecoder(f *testing.F) {
	f.Add([]byte("*HQ,356123456789012,V1,100000,A,1304.9620,N,08016.2420,E,025.00,180,281226,FFFFFBFF#"))
	f.Add([]byte("*HQ,356123456789012,HTBT#"))
	f.Add(seedHex("2435612345671000002812261304962005080162420E025180FFFFFBFF000000"))

	fd := &FrameDecoder{maxBytes: 16384}
	f.Fuzz(func(t *testing.T, data []byte) {
		frame, consumed, err := fd.ExtractFrame(data)
		if err != nil {
			return
		}
		if frame == nil && consumed != 0 {
			t.Fatalf("nil frame with non-zero consumed=%d", consumed)
		}
		if frame != nil && (consumed <= 0 || consumed > len(data)) {
			t.Fatalf("invalid consumed=%d for len=%d", consumed, len(data))
		}
	})
}

func FuzzH02Decode(f *testing.F) {
	f.Add([]byte("*HQ,356123456789012,V1,100000,A,1304.9620,N,08016.2420,E,025.00,180,281226,FFFFFBFF#"))
	f.Add([]byte("*HQ,356123456789012,HTBT#"))
	f.Add(seedHex("2435612345671000002812261304962005080162420E025180FFFFFBFF000000"))

	p := NewTCP(5013, 16384, true)
	dec := p.NewDecoder()
	f.Fuzz(func(t *testing.T, frame []byte) {
		res, err := dec.Decode(context.Background(), newFakeSession(), frame)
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
