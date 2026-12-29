package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Device status values matching the CHECK constraint in migration 000004.
const (
	DeviceStatusOnline  = "online"
	DeviceStatusOffline = "offline"
	DeviceStatusUnknown = "unknown"
)

// Standardized telemetry attribute keys stored inside positions.attributes JSONB.
const (
	AttrIgnition      = "ignition"
	AttrMotion        = "motion"
	AttrOdometer      = "odometer"
	AttrTotalDistance = "totalDistance"
	AttrDistance      = "distance"
	AttrSat           = "sat"
	AttrHDOP          = "hdop"
	AttrRSSI          = "rssi"
	AttrBatteryLevel  = "batteryLevel"
	AttrPower         = "power"
	AttrAlarm         = "alarm"
)

// Standardized domain event types.
const (
	EventDeviceOnline    = "deviceOnline"
	EventDeviceOffline   = "deviceOffline"
	EventDeviceUnknown   = "deviceUnknown"
	EventDeviceMoving    = "deviceMoving"
	EventDeviceStopped   = "deviceStopped"
	EventDeviceOverspeed = "deviceOverspeed"
	EventGeofenceEnter   = "geofenceEnter"
	EventGeofenceExit    = "geofenceExit"
	EventAlarm           = "alarm"
	EventIgnitionOn      = "ignitionOn"
	EventIgnitionOff     = "ignitionOff"
	EventMaintenance     = "maintenance"
	EventDriverChanged   = "driverChanged"
	EventCommandResult   = "commandResult"
)

// Command lifecycle statuses.
const (
	CommandStatusPending = "pending"
	CommandStatusQueued  = "queued"
	CommandStatusSent    = "sent"
	CommandStatusAcked   = "acked"
	CommandStatusFailed  = "failed"
	CommandStatusExpired = "expired"
)

type Device struct {
	ID              uuid.UUID       `json:"id"`
	OrganizationID  uuid.UUID       `json:"organization_id"`
	GroupID         *uuid.UUID      `json:"group_id"`
	CurrentDriverID *uuid.UUID      `json:"current_driver_id"`
	CalendarID      *uuid.UUID      `json:"calendar_id"`
	Name            string          `json:"name"`
	UniqueID        string          `json:"unique_id"`
	Status          string          `json:"status"`
	LastUpdate      *time.Time      `json:"last_update"`
	ProtocolHint    string          `json:"protocol_hint"`
	Category        string          `json:"category"`
	Model           string          `json:"model"`
	Phone           string          `json:"phone"`
	Contact         string          `json:"contact"`
	ExpirationTime  *time.Time      `json:"expiration_time"`
	DisabledAt      *time.Time      `json:"disabled_at"`
	Attributes      json.RawMessage `json:"attributes"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

type LatestPosition struct {
	DeviceID       uuid.UUID       `json:"device_id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	PositionID     int64           `json:"position_id"`
	Protocol       string          `json:"protocol"`
	FixTime        time.Time       `json:"fix_time"`
	ServerTime     time.Time       `json:"server_time"`
	Valid          bool            `json:"valid"`
	Latitude       float64         `json:"latitude"`
	Longitude      float64         `json:"longitude"`
	AltitudeM      float64         `json:"altitude_m"`
	SpeedKPH       float64         `json:"speed_kph"`
	Course         float64         `json:"course"`
	Address        *string         `json:"address"`
	Attributes     json.RawMessage `json:"attributes"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type DeviceWithLatestPosition struct {
	Device
	LatestPosition *LatestPosition `json:"latest_position"`
}

type Position struct {
	ID             int64           `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	DeviceID       uuid.UUID       `json:"device_id"`
	Protocol       string          `json:"protocol"`
	ServerTime     time.Time       `json:"server_time"`
	DeviceTime     time.Time       `json:"device_time"`
	FixTime        time.Time       `json:"fix_time"`
	Valid          bool            `json:"valid"`
	Latitude       float64         `json:"latitude"`
	Longitude      float64         `json:"longitude"`
	AltitudeM      float64         `json:"altitude_m"`
	SpeedKPH       float64         `json:"speed_kph"`
	Course         float64         `json:"course"`
	AccuracyM      *float64        `json:"accuracy_m"`
	Address        *string         `json:"address"`
	Network        json.RawMessage `json:"network"`
	Attributes     json.RawMessage `json:"attributes"`
}

type Geofence struct {
	ID             uuid.UUID       `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	CalendarID     *uuid.UUID      `json:"calendar_id"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	AreaType       string          `json:"area_type"`
	Geometry       json.RawMessage `json:"geometry"`
	RadiusM        *float64        `json:"radius_m"`
	Attributes     json.RawMessage `json:"attributes"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Driver struct {
	ID             uuid.UUID       `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	Name           string          `json:"name"`
	UniqueID       string          `json:"unique_id"`
	Phone          string          `json:"phone"`
	LicenseNumber  string          `json:"license_number"`
	Attributes     json.RawMessage `json:"attributes"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Event struct {
	ID             int64           `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	DeviceID       uuid.UUID       `json:"device_id"`
	Type           string          `json:"type"`
	EventTime      time.Time       `json:"event_time"`
	PositionID     *int64          `json:"position_id"`
	PositionTime   *time.Time      `json:"position_time"`
	GeofenceID     *uuid.UUID      `json:"geofence_id"`
	MaintenanceID  *uuid.UUID      `json:"maintenance_id"`
	Attributes     json.RawMessage `json:"attributes"`
	AcknowledgedAt *time.Time      `json:"acknowledged_at"`
	AcknowledgedBy *uuid.UUID      `json:"acknowledged_by"`
	CreatedAt      time.Time       `json:"created_at"`
}

type Calendar struct {
	ID             uuid.UUID       `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	ICalData       string          `json:"ical_data"`
	Attributes     json.RawMessage `json:"attributes"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Maintenance struct {
	ID             uuid.UUID       `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	Name           string          `json:"name"`
	Type           string          `json:"type"`
	StartValue     float64         `json:"start_value"`
	PeriodValue    float64         `json:"period_value"`
	Attributes     json.RawMessage `json:"attributes"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type SavedCommand struct {
	ID             uuid.UUID       `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	Description    string          `json:"description"`
	Type           string          `json:"type"`
	TextChannel    bool            `json:"text_channel"`
	Attributes     json.RawMessage `json:"attributes"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Command struct {
	ID             uuid.UUID       `json:"id"`
	OrganizationID uuid.UUID       `json:"organization_id"`
	DeviceID       uuid.UUID       `json:"device_id"`
	SavedCommandID *uuid.UUID      `json:"saved_command_id"`
	CreatedBy      *uuid.UUID      `json:"created_by"`
	Type           string          `json:"type"`
	TextChannel    bool            `json:"text_channel"`
	Payload        json.RawMessage `json:"payload"`
	Status         string          `json:"status"`
	Attempts       int             `json:"attempts"`
	ErrorMessage   string          `json:"error_message"`
	SentAt         *time.Time      `json:"sent_at"`
	AckedAt        *time.Time      `json:"acked_at"`
	ExpiresAt      *time.Time      `json:"expires_at"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type UnknownDevice struct {
	UniqueID      string          `json:"unique_id"`
	Protocol      string          `json:"protocol"`
	LastIP        *string         `json:"last_ip"`
	PacketCount   int64           `json:"packet_count"`
	SamplePayload json.RawMessage `json:"sample_payload"`
	FirstSeenAt   time.Time       `json:"first_seen_at"`
	LastSeenAt    time.Time       `json:"last_seen_at"`
}
