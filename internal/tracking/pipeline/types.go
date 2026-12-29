package pipeline

import (
	"time"

	"github.com/google/uuid"

	"app/internal/tracking/protocol"
)

// FilterReason identifies why a position was suppressed by the noise filter.
type FilterReason string

const (
	FilterNone        FilterReason = ""
	FilterInvalidGeo  FilterReason = "invalid_geo"
	FilterZeroCoords  FilterReason = "zero_coords"
	FilterInvalidFlag FilterReason = "invalid_flag"
	FilterMaxSpeed    FilterReason = "max_speed"
	FilterMaxHDOP     FilterReason = "max_hdop"
	FilterMaxAccuracy FilterReason = "max_accuracy"
	FilterDuplicate   FilterReason = "duplicate"
	FilterMinDistance FilterReason = "min_distance"
	FilterMinPeriod   FilterReason = "min_period"
)

// DeviceState captures the latest chronological state for one device across batches.
type DeviceState struct {
	DeviceID        uuid.UUID      `json:"device_id"`
	OrganizationID  uuid.UUID      `json:"organization_id"`
	LastFixTime     time.Time      `json:"last_fix_time"`
	LastServerTime  time.Time      `json:"last_server_time"`
	LastLat         float64        `json:"last_lat"`
	LastLon         float64        `json:"last_lon"`
	LastValid       bool           `json:"last_valid"`
	TotalDistanceM  float64        `json:"total_distance_m"`
	EngineHoursMS   int64          `json:"engine_hours_ms"`
	Motion          bool           `json:"motion"`
	MotionSince     time.Time      `json:"motion_since"`
	Ignition        *bool          `json:"ignition,omitempty"`
	CurrentDriverID *uuid.UUID     `json:"current_driver_id,omitempty"`
	LastDriverUID   string         `json:"last_driver_uid,omitempty"`
	LastGeocodeLat  float64        `json:"last_geocode_lat"`
	LastGeocodeLon  float64        `json:"last_geocode_lon"`
	LastAddress     string         `json:"last_address,omitempty"`
	LastAttrs       map[string]any `json:"last_attrs,omitempty"`
}

// EnrichedPosition carries canonical telemetry ready for batch persistence and fan-out.
type EnrichedPosition struct {
	ID              int64          `json:"id,omitempty"`
	OrganizationID  uuid.UUID      `json:"organization_id"`
	DeviceID        uuid.UUID      `json:"device_id"`
	UniqueID        string         `json:"unique_id"`
	Protocol        string         `json:"protocol"`
	ServerTime      time.Time      `json:"server_time"`
	DeviceTime      time.Time      `json:"device_time"`
	FixTime         time.Time      `json:"fix_time"`
	Valid           bool           `json:"valid"`
	Latitude        float64        `json:"latitude"`
	Longitude       float64        `json:"longitude"`
	AltitudeM       float64        `json:"altitude_m"`
	SpeedKPH        float64        `json:"speed_kph"`
	Course          float64        `json:"course"`
	AccuracyM       *float64       `json:"accuracy_m,omitempty"`
	Address         string         `json:"address,omitempty"`
	Network         map[string]any `json:"network,omitempty"`
	Attributes      map[string]any `json:"attributes"`
	OutOfOrder      bool           `json:"out_of_order"`
	DistanceDeltaM  float64        `json:"distance_delta_m"`
	TotalDistanceM  float64        `json:"total_distance_m"`
	EngineHoursMS   int64          `json:"engine_hours_ms"`
	CurrentDriverID *uuid.UUID     `json:"current_driver_id,omitempty"`
	DriverChanged   bool           `json:"driver_changed,omitempty"`
}

// TransitionEvent is emitted downstream to Step 07 (`traccar:events:pending`).
type TransitionEvent struct {
	OrganizationID uuid.UUID      `json:"organization_id"`
	DeviceID       uuid.UUID      `json:"device_id"`
	PositionID     int64          `json:"position_id,omitempty"`
	GeofenceID     *uuid.UUID     `json:"geofence_id,omitempty"`
	Type           string         `json:"type"`
	EventTime      time.Time      `json:"event_time"`
	Attributes     map[string]any `json:"attributes,omitempty"`
}

// GeofenceStateChange describes an enter/exit transition detected by PostGIS evaluation.
type GeofenceStateChange struct {
	OrganizationID uuid.UUID
	DeviceID       uuid.UUID
	GeofenceID     uuid.UUID
	GeofenceName   string
	Inside         bool
	ChangedAt      time.Time
}

// ProcessedBatchItem bundles a persisted position with its emitted transitions.
type ProcessedBatchItem struct {
	Position    EnrichedPosition
	Transitions []TransitionEvent
}

// RawMessageEnvelope wraps a raw position for Redis Streams transport.
type RawMessageEnvelope struct {
	Position protocol.RawPosition `json:"position"`
}
