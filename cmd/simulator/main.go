package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"app/internal/geo"
	"app/internal/tracking/protocol/binutil"
)

// Config configures a synthetic multi-device GPS simulator run.
type Config struct {
	Protocol  string
	Host      string
	Port      int
	Devices   int
	StartIMEI string
	Count     int
	Interval  time.Duration
	Lat       float64
	Lon       float64
	SpeedKPH  float64
	Codec     string
	Secret    string
	Timeout   time.Duration
}

// Stats summarizes simulator throughput and ACK latency percentiles.
type Stats struct {
	Sent    int64
	Acked   int64
	Failed  int64
	Elapsed time.Duration
	MsgPerS float64
	P50     time.Duration
	P95     time.Duration
	Max     time.Duration
}

// RoutePoint returns a smooth circular-route position and heading for step i.
func RoutePoint(baseLat, baseLon, speedKPH float64, deviceIdx, step int) (lat, lon, course float64) {
	radiusDeg := 0.005 + float64(deviceIdx%5)*0.001
	angle := float64(step)*0.15 + float64(deviceIdx)*0.3
	lat = baseLat + radiusDeg*math.Sin(angle)
	lon = baseLon + radiusDeg*math.Cos(angle)
	// Tangent heading clockwise from North.
	headingDeg := math.Atan2(-math.Sin(angle), math.Cos(angle)) * 180.0 / math.Pi
	if speedKPH == 0 {
		headingDeg = 0
	}
	return lat, lon, geo.NormalizeCourse(headingDeg)
}

// FormatIMEI increments a numeric IMEI string while preserving zero padding.
func FormatIMEI(startIMEI string, offset int) (string, error) {
	base, err := strconv.ParseUint(strings.TrimSpace(startIMEI), 10, 64)
	if err != nil {
		return "", fmt.Errorf("invalid --start-imei %q: %w", startIMEI, err)
	}
	s := strconv.FormatUint(base+uint64(offset), 10)
	if len(s) < len(startIMEI) {
		s = strings.Repeat("0", len(startIMEI)-len(s)) + s
	}
	return s, nil
}

// BuildGT06Login constructs a CRC-ITU-protected GT06 0x01 login frame.
func BuildGT06Login(imei string, serial uint16) ([]byte, error) {
	padded := imei
	if len(padded)%2 == 1 {
		padded = "0" + padded
	}
	bcd, err := hex.DecodeString(padded)
	if err != nil || len(bcd) != 8 {
		return nil, fmt.Errorf("gt06 imei must fit in 16 BCD digits: %q", imei)
	}
	body := make([]byte, 0, 12)
	body = append(body, 0x0D, 0x01)
	body = append(body, bcd...)
	body = append(body, byte(serial>>8), byte(serial))
	return wrapGT06(body), nil
}

// BuildGT06Location constructs a CRC-ITU-protected GT06 0x12 location frame.
func BuildGT06Location(ts time.Time, lat, lon, speedKPH, course float64, serial uint16) []byte {
	t := ts.UTC()
	cs := uint16(geo.NormalizeCourse(course)) & 0x03FF
	cs |= 0x1000 // valid GPS
	if lat >= 0 {
		cs |= 0x0800 // North
	}
	if lon >= 0 {
		cs |= 0x0400 // East
	}
	absLat := uint32(math.Round(math.Abs(lat) * 1800000.0))
	absLon := uint32(math.Round(math.Abs(lon) * 1800000.0))
	spd := byte(binutil.ClampFloat(speedKPH, 0, 255))

	body := make([]byte, 0, 33)
	body = append(body, 0x1F, 0x12)
	body = append(body, byte(t.Year()-2000), byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()), byte(t.Second()))
	body = append(body, 0xCA) // 10 satellites
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], absLat)
	body = append(body, buf[:]...)
	binary.BigEndian.PutUint32(buf[:], absLon)
	body = append(body, buf[:]...)
	body = append(body, spd, byte(cs>>8), byte(cs))
	// 8B placeholder LBS
	body = append(body, 0x01, 0x94, 0x28, 0x1A, 0x2B, 0x00, 0x12, 0x34)
	body = append(body, byte(serial>>8), byte(serial))
	return wrapGT06(body)
}

func wrapGT06(body []byte) []byte {
	frame := make([]byte, 0, 2+len(body)+4)
	frame = append(frame, 0x78, 0x78)
	frame = append(frame, body...)
	crc := binutil.CRC16ITU(body)
	frame = append(frame, byte(crc>>8), byte(crc), 0x0D, 0x0A)
	return frame
}

// BuildTeltonikaHandshake builds a 2-byte big-endian length-prefixed IMEI handshake.
func BuildTeltonikaHandshake(imei string) []byte {
	frame := make([]byte, 2+len(imei))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(imei)))
	copy(frame[2:], imei)
	return frame
}

// BuildTeltonikaAVL builds a single-record Teltonika Codec 8 or 8E AVL frame with CRC-16/IBM.
func BuildTeltonikaAVL(codec string, ts time.Time, lat, lon, speedKPH, course float64) []byte {
	use8E := strings.EqualFold(codec, "8e")
	body := make([]byte, 0, 64)
	if use8E {
		body = append(body, 0x8E, 0x01)
	} else {
		body = append(body, 0x08, 0x01)
	}
	var b8 [8]byte
	binary.BigEndian.PutUint64(b8[:], uint64(ts.UTC().UnixMilli()))
	body = append(body, b8[:]...)
	body = append(body, 0x00) // priority

	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], uint32(int32(math.Round(lon*1e7))))
	body = append(body, b4[:]...)
	binary.BigEndian.PutUint32(b4[:], uint32(int32(math.Round(lat*1e7))))
	body = append(body, b4[:]...)

	var b2 [2]byte
	binary.BigEndian.PutUint16(b2[:], 12) // alt
	body = append(body, b2[:]...)
	binary.BigEndian.PutUint16(b2[:], uint16(geo.NormalizeCourse(course)))
	body = append(body, b2[:]...)
	body = append(body, 10) // sat
	binary.BigEndian.PutUint16(b2[:], uint16(binutil.ClampFloat(speedKPH, 0, 65535)))
	body = append(body, b2[:]...)

	if use8E {
		// eventID=0, totalIO=1, 1B count=1 (id=239 val=1), 2B/4B/8B/X counts=0
		body = append(body, 0x00, 0x00, 0x00, 0x01)
		body = append(body, 0x00, 0x01, 0x00, 0xEF, 0x01)
		body = append(body, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00)
	} else {
		// eventID=0, totalIO=1, 1B count=1 (id=239 val=1), 2B/4B/8B counts=0
		body = append(body, 0x00, 0x01)
		body = append(body, 0x01, 0xEF, 0x01)
		body = append(body, 0x00, 0x00, 0x00)
	}
	body = append(body, 0x01) // numData2

	frame := make([]byte, 12+len(body))
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(body)))
	copy(frame[8:], body)
	crc := binutil.CRC16IBM(body)
	binary.BigEndian.PutUint32(frame[8+len(body):], uint32(crc))
	return frame
}

// BuildH02V1 formats an ASCII H02 V1 frame with coordinates converted to DDMM.MMMM / DDDMM.MMMM.
func BuildH02V1(imei string, ts time.Time, lat, lon, speedKPH, course float64) []byte {
	t := ts.UTC()
	latHemi := "N"
	if lat < 0 {
		latHemi = "S"
	}
	lonHemi := "E"
	if lon < 0 {
		lonHemi = "W"
	}
	latAbs := math.Abs(lat)
	latDeg := int(latAbs)
	latMin := (latAbs - float64(latDeg)) * 60.0

	lonAbs := math.Abs(lon)
	lonDeg := int(lonAbs)
	lonMin := (lonAbs - float64(lonDeg)) * 60.0

	knots := speedKPH / 1.852
	return []byte(fmt.Sprintf("*HQ,%s,V1,%s,A,%02d%07.4f,%s,%03d%07.4f,%s,%06.2f,%03d,%s,FFFFFBFF#",
		imei, t.Format("150405"), latDeg, latMin, latHemi, lonDeg, lonMin, lonHemi, knots, int(geo.NormalizeCourse(course)), t.Format("020106")))
}

func defaultPort(proto string) int {
	switch proto {
	case "osmand":
		return 5055
	case "gt06":
		return 5023
	case "teltonika":
		return 5027
	case "h02", "h02-udp":
		return 5013
	default:
		return 0
	}
}

// Run executes the simulation and returns aggregated stats.
func Run(ctx context.Context, cfg Config) (Stats, error) {
	proto := strings.ToLower(strings.TrimSpace(cfg.Protocol))
	if cfg.Port <= 0 {
		cfg.Port = defaultPort(proto)
	}
	if cfg.Port <= 0 {
		return Stats{}, fmt.Errorf("unsupported --protocol %q (use osmand|gt06|teltonika|h02|h02-udp)", cfg.Protocol)
	}
	if cfg.Devices < 1 || cfg.Count < 1 {
		return Stats{}, fmt.Errorf("--devices and --count must be >= 1")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
	}

	var sent, acked, failed atomic.Int64
	var latMu sync.Mutex
	latencies := make([]time.Duration, 0, cfg.Devices*cfg.Count)
	recordLatency := func(d time.Duration) {
		latMu.Lock()
		latencies = append(latencies, d)
		latMu.Unlock()
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	start := time.Now()
	var wg sync.WaitGroup

	for i := range cfg.Devices {
		imei, err := FormatIMEI(cfg.StartIMEI, i)
		if err != nil {
			return Stats{}, err
		}
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			runDevice(ctx, proto, addr, cfg, idx, id, &sent, &acked, &failed, recordLatency)
		}(i, imei)
	}
	wg.Wait()

	elapsed := time.Since(start)
	stats := Stats{
		Sent:    sent.Load(),
		Acked:   acked.Load(),
		Failed:  failed.Load(),
		Elapsed: elapsed,
	}
	if elapsed > 0 {
		stats.MsgPerS = float64(stats.Sent) / elapsed.Seconds()
	}
	if len(latencies) > 0 {
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		stats.P50 = latencies[(len(latencies)-1)*50/100]
		stats.P95 = latencies[(len(latencies)-1)*95/100]
		stats.Max = latencies[len(latencies)-1]
	}
	return stats, nil
}

func runDevice(ctx context.Context, proto, addr string, cfg Config, idx int, imei string, sent, acked, failed *atomic.Int64, recordLatency func(time.Duration)) {
	switch proto {
	case "osmand":
		client := &http.Client{Timeout: cfg.Timeout}
		for step := range cfg.Count {
			if ctx.Err() != nil {
				return
			}
			lat, lon, course := RoutePoint(cfg.Lat, cfg.Lon, cfg.SpeedKPH, idx, step)
			q := url.Values{
				"id":        {imei},
				"lat":       {fmt.Sprintf("%.6f", lat)},
				"lon":       {fmt.Sprintf("%.6f", lon)},
				"timestamp": {strconv.FormatInt(time.Now().UTC().Unix(), 10)},
				"speed":     {fmt.Sprintf("%.2f", cfg.SpeedKPH/1.852)},
				"bearing":   {fmt.Sprintf("%.1f", course)},
				"ignition":  {"true"},
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/?"+q.Encode(), nil)
			if err != nil {
				failed.Add(1)
				continue
			}
			if cfg.Secret != "" {
				req.Header.Set("X-OsmAnd-Secret", cfg.Secret)
			}
			t0 := time.Now()
			sent.Add(1)
			resp, err := client.Do(req)
			if err != nil {
				failed.Add(1)
			} else {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					acked.Add(1)
					recordLatency(time.Since(t0))
				} else {
					failed.Add(1)
				}
			}
			sleepStep(ctx, cfg.Interval, step, cfg.Count)
		}

	case "gt06":
		conn, err := net.DialTimeout("tcp", addr, cfg.Timeout)
		if err != nil {
			failed.Add(int64(cfg.Count))
			return
		}
		defer func() { _ = conn.Close() }()
		login, err := BuildGT06Login(imei, 1)
		if err != nil {
			failed.Add(int64(cfg.Count))
			return
		}
		_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
		if _, err := conn.Write(login); err != nil {
			failed.Add(int64(cfg.Count))
			return
		}
		ack := make([]byte, 10)
		if _, err := io.ReadFull(conn, ack); err != nil {
			failed.Add(int64(cfg.Count))
			return
		}
		for step := range cfg.Count {
			if ctx.Err() != nil {
				return
			}
			lat, lon, course := RoutePoint(cfg.Lat, cfg.Lon, cfg.SpeedKPH, idx, step)
			pkt := BuildGT06Location(time.Now().UTC(), lat, lon, cfg.SpeedKPH, course, uint16(step+2))
			t0 := time.Now()
			sent.Add(1)
			_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
			if _, err := conn.Write(pkt); err != nil {
				failed.Add(1)
				return
			}
			if _, err := io.ReadFull(conn, ack); err != nil {
				failed.Add(1)
				return
			}
			acked.Add(1)
			recordLatency(time.Since(t0))
			sleepStep(ctx, cfg.Interval, step, cfg.Count)
		}

	case "teltonika":
		conn, err := net.DialTimeout("tcp", addr, cfg.Timeout)
		if err != nil {
			failed.Add(int64(cfg.Count))
			return
		}
		defer func() { _ = conn.Close() }()
		hs := BuildTeltonikaHandshake(imei)
		_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
		if _, err := conn.Write(hs); err != nil {
			failed.Add(int64(cfg.Count))
			return
		}
		okByte := make([]byte, 1)
		if _, err := io.ReadFull(conn, okByte); err != nil || okByte[0] != 0x01 {
			failed.Add(int64(cfg.Count))
			return
		}
		ack := make([]byte, 4)
		for step := range cfg.Count {
			if ctx.Err() != nil {
				return
			}
			lat, lon, course := RoutePoint(cfg.Lat, cfg.Lon, cfg.SpeedKPH, idx, step)
			pkt := BuildTeltonikaAVL(cfg.Codec, time.Now().UTC(), lat, lon, cfg.SpeedKPH, course)
			t0 := time.Now()
			sent.Add(1)
			_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
			if _, err := conn.Write(pkt); err != nil {
				failed.Add(1)
				return
			}
			if _, err := io.ReadFull(conn, ack); err != nil || !bytes.Equal(ack, []byte{0, 0, 0, 1}) {
				failed.Add(1)
				return
			}
			acked.Add(1)
			recordLatency(time.Since(t0))
			sleepStep(ctx, cfg.Interval, step, cfg.Count)
		}

	case "h02":
		conn, err := net.DialTimeout("tcp", addr, cfg.Timeout)
		if err != nil {
			failed.Add(int64(cfg.Count))
			return
		}
		defer func() { _ = conn.Close() }()
		for step := range cfg.Count {
			if ctx.Err() != nil {
				return
			}
			lat, lon, course := RoutePoint(cfg.Lat, cfg.Lon, cfg.SpeedKPH, idx, step)
			pkt := BuildH02V1(imei, time.Now().UTC(), lat, lon, cfg.SpeedKPH, course)
			t0 := time.Now()
			sent.Add(1)
			_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
			if _, err := conn.Write(pkt); err != nil {
				failed.Add(1)
				return
			}
			acked.Add(1)
			recordLatency(time.Since(t0))
			sleepStep(ctx, cfg.Interval, step, cfg.Count)
		}

	case "h02-udp":
		conn, err := net.DialTimeout("udp", addr, cfg.Timeout)
		if err != nil {
			failed.Add(int64(cfg.Count))
			return
		}
		defer func() { _ = conn.Close() }()
		for step := range cfg.Count {
			if ctx.Err() != nil {
				return
			}
			lat, lon, course := RoutePoint(cfg.Lat, cfg.Lon, cfg.SpeedKPH, idx, step)
			pkt := BuildH02V1(imei, time.Now().UTC(), lat, lon, cfg.SpeedKPH, course)
			t0 := time.Now()
			sent.Add(1)
			_ = conn.SetWriteDeadline(time.Now().Add(cfg.Timeout))
			if _, err := conn.Write(pkt); err != nil {
				failed.Add(1)
				continue
			}
			acked.Add(1)
			recordLatency(time.Since(t0))
			sleepStep(ctx, cfg.Interval, step, cfg.Count)
		}
	}
}

func sleepStep(ctx context.Context, interval time.Duration, step, count int) {
	if interval <= 0 || step >= count-1 {
		return
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func main() {
	var cfg Config
	flag.StringVar(&cfg.Protocol, "protocol", "", "osmand | gt06 | teltonika | h02 | h02-udp (required)")
	flag.StringVar(&cfg.Host, "host", "127.0.0.1", "Target host")
	flag.IntVar(&cfg.Port, "port", 0, "Target port (0 = auto-matched protocol default)")
	flag.IntVar(&cfg.Devices, "devices", 10, "Concurrent virtual trackers")
	flag.StringVar(&cfg.StartIMEI, "start-imei", "860000000000001", "Starting IMEI")
	flag.IntVar(&cfg.Count, "count", 10, "Fixes per device")
	flag.DurationVar(&cfg.Interval, "interval", time.Second, "Delay between fixes (0s for burst)")
	flag.Float64Var(&cfg.Lat, "lat", 13.0827, "Starting latitude")
	flag.Float64Var(&cfg.Lon, "lon", 80.2707, "Starting longitude")
	flag.Float64Var(&cfg.SpeedKPH, "speed-kph", 45.0, "Simulated speed in km/h")
	flag.StringVar(&cfg.Codec, "codec", "8", "Teltonika codec: 8 or 8e")
	flag.StringVar(&cfg.Secret, "secret", "", "Optional OsmAnd X-OsmAnd-Secret")
	flag.DurationVar(&cfg.Timeout, "timeout", 5*time.Second, "Per-operation network timeout")
	flag.Parse()

	if cfg.Protocol == "" {
		fmt.Fprintln(os.Stderr, "error: --protocol is required")
		flag.Usage()
		os.Exit(2)
	}

	fmt.Fprintf(os.Stderr, "Reminder: IMEIs starting at %s (%d device(s)) must exist in `devices` or they will populate `unknown_devices`.\n", cfg.StartIMEI, cfg.Devices)

	stats, err := Run(context.Background(), cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "simulator error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("protocol=%s sent=%d acked=%d failed=%d elapsed=%s rate=%.1f/s p50=%s p95=%s max=%s\n",
		cfg.Protocol, stats.Sent, stats.Acked, stats.Failed, stats.Elapsed.Round(time.Millisecond),
		stats.MsgPerS, stats.P50.Round(time.Microsecond), stats.P95.Round(time.Microsecond), stats.Max.Round(time.Microsecond))

	if stats.Failed > 0 {
		os.Exit(1)
	}
}
