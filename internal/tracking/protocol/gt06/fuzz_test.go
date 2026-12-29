package gt06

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

func FuzzGT06FrameDecoder(f *testing.F) {
	f.Add(seedHex("78780D01086000000000000100018CA60D0A"))
	f.Add(seedHex("78781F121A0C1C0A0000CA016753BC089CB35C2D1CB40194281A2B00123400026A6C0D0A"))
	f.Add(seedHex("78780A130605040002000362060D0A"))
	f.Add(seedHex("79790005130001"))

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

func FuzzGT06Decode(f *testing.F) {
	f.Add(seedHex("78780D01086000000000000100018CA60D0A"))
	f.Add(seedHex("78781F121A0C1C0A0000CA016753BC089CB35C2D1CB40194281A2B00123400026A6C0D0A"))
	f.Add(seedHex("78780A130605040002000362060D0A"))
	f.Add(seedHex("787825161A0C1C0A0500C8016753BC089CB35C3C1C5A090194281A2B0012340A040301020004DEC70D0A"))

	p := New(5023, 16384, 0)
	dec := p.NewDecoder()
	f.Fuzz(func(t *testing.T, frame []byte) {
		sess := newFakeSession()
		_, _ = sess.BindDevice(context.Background(), "860000000000001")
		res, err := dec.Decode(context.Background(), sess, frame)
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
