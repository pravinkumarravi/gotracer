package teltonika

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

func FuzzTeltonikaFrameDecoder(f *testing.F) {
	f.Add(seedHex("000F383630303030303030303030303031"))
	f.Add(seedHex("00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716"))
	f.Add(seedHex("00000000000000378E01000001A2BC17B500002FD8563807CC42F8000C005A0B003400EF0003000100EF010001004230D400000000000101810003414243010000F475"))

	f.Fuzz(func(t *testing.T, data []byte) {
		fd := &FrameDecoder{maxBytes: 16384}
		rest := data
		for len(rest) > 0 {
			frame, consumed, err := fd.ExtractFrame(rest)
			if err != nil {
				return
			}
			if frame == nil {
				if consumed != 0 {
					t.Fatalf("nil frame with non-zero consumed=%d", consumed)
				}
				return
			}
			if consumed <= 0 || consumed > len(rest) {
				t.Fatalf("invalid consumed=%d for len=%d", consumed, len(rest))
			}
			rest = rest[consumed:]
		}
	})
}

func FuzzTeltonikaDecode(f *testing.F) {
	f.Add(seedHex("000F383630303030303030303030303031"), false)
	f.Add(seedHex("00000000000000280801000001A2BC17B500002FD8563807CC42F8000C00B409002DEF0302EF01F0010142316A0000010000A716"), true)
	f.Add(seedHex("00000000000000378E01000001A2BC17B500002FD8563807CC42F8000C005A0B003400EF0003000100EF010001004230D400000000000101810003414243010000F475"), true)

	p := New(5027, 16384)
	dec := p.NewDecoder()
	f.Fuzz(func(t *testing.T, frame []byte, bound bool) {
		sess := newFakeSession()
		if bound {
			_, _ = sess.BindDevice(context.Background(), "860000000000001")
		}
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
