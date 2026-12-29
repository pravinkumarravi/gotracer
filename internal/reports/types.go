package reports

import (
	"time"

	"github.com/google/uuid"
)

// PositionPoint is a canonical historical telemetry point used by report calculators.
type PositionPoint struct {
	ID         int64          `json:"id"`
	DeviceID   uuid.UUID      `json:"device_id"`
	FixTime    time.Time      `json:"fix_time"`
	Latitude   float64        `json:"latitude"`
	Longitude  float64        `json:"longitude"`
	AltitudeM  float64        `json:"altitude_m"`
	SpeedKPH   float64        `json:"speed_kph"`
	Course     float64        `json:"course"`
	Valid      bool           `json:"valid"`
	Address    string         `json:"address,omitempty"`
	Motion     *bool          `json:"motion,omitempty"`
	HoursMS    int64          `json:"hours_ms,omitempty"`
	DistanceM  float64        `json:"distance_m,omitempty"`
	DriverID   *uuid.UUID     `json:"driver_id,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// SegmentConfig controls deterministic trip and stop segmentation.
type SegmentConfig struct {
	SpeedThresholdKPH float64
	MinTripDuration   time.Duration
	MinStopDuration   time.Duration
	MinTripDistanceM  float64
}

func DefaultSegmentConfig() SegmentConfig {
	return SegmentConfig{
		SpeedThresholdKPH: 2.0,
		MinTripDuration:   60 * time.Second,
		MinStopDuration:   2 * time.Minute,
		MinTripDistanceM:  50.0,
	}
}

// Trip represents a contiguous moving segment.
type Trip struct {
	DeviceID     uuid.UUID  `json:"device_id"`
	DriverID     *uuid.UUID `json:"driver_id,omitempty"`
	StartTime    time.Time  `json:"start_time"`
	EndTime      time.Time  `json:"end_time"`
	DurationSec  int64      `json:"duration_sec"`
	DistanceM    float64    `json:"distance_m"`
	AvgSpeedKPH  float64    `json:"avg_speed_kph"`
	MaxSpeedKPH  float64    `json:"max_speed_kph"`
	StartLat     float64    `json:"start_lat"`
	StartLon     float64    `json:"start_lon"`
	EndLat       float64    `json:"end_lat"`
	EndLon       float64    `json:"end_lon"`
	StartAddress string     `json:"start_address,omitempty"`
	EndAddress   string     `json:"end_address,omitempty"`
}

// Stop represents a contiguous stationary segment.
type Stop struct {
	DeviceID    uuid.UUID `json:"device_id"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	DurationSec int64     `json:"duration_sec"`
	Latitude    float64   `json:"latitude"`
	Longitude   float64   `json:"longitude"`
	Address     string    `json:"address,omitempty"`
}

// Summary aggregates per-device telemetry and event totals over a report window.
type Summary struct {
	DeviceID       uuid.UUID `json:"device_id"`
	DeviceName     string    `json:"device_name,omitempty"`
	DistanceM      float64   `json:"distance_m"`
	MaxSpeedKPH    float64   `json:"max_speed_kph"`
	AvgSpeedKPH    float64   `json:"avg_speed_kph"`
	EngineHoursMS  int64     `json:"engine_hours_ms"`
	OverspeedCount int64     `json:"overspeed_count"`
	EventsCount    int64     `json:"events_count"`
	PointsCount    int       `json:"points_count"`
}
