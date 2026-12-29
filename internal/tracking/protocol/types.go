package protocol

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

type Transport string

const (
	TransportTCP  Transport = "tcp"
	TransportUDP  Transport = "udp"
	TransportHTTP Transport = "http"
)

var (
	ErrUnknownDevice      = errors.New("unknown device")
	ErrDeviceDisabled     = errors.New("device disabled")
	ErrDeviceExpired      = errors.New("device expired")
	ErrInvalidFrame       = errors.New("invalid frame")
	ErrFrameTooLarge      = errors.New("frame exceeds maximum allowed size")
	ErrUnsupportedCommand = errors.New("outbound command not supported by protocol")
	ErrQueueFull          = errors.New("ingestion queue saturated")
	ErrSessionClosed      = errors.New("session closed")
	ErrDeviceNotConnected = errors.New("device has no active session")
)

// RawPosition uses canonical Traccar Go units everywhere (WGS84, km/h, meters, UTC, [0,360)).
type RawPosition struct {
	OrganizationID uuid.UUID
	DeviceID       uuid.UUID
	UniqueID       string
	Protocol       string
	RemoteIP       string
	ServerTime     time.Time
	DeviceTime     time.Time
	FixTime        time.Time
	Valid          bool
	Latitude       float64
	Longitude      float64
	AltitudeM      float64
	SpeedKPH       float64
	Course         float64
	AccuracyM      *float64
	Network        map[string]any
	Attributes     map[string]any
}

// DeviceIdentity is the minimal auth/routing projection returned by DeviceResolver.
type DeviceIdentity struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	UniqueID       string     `json:"unique_id"`
	ProtocolHint   string     `json:"protocol_hint"`
	Disabled       bool       `json:"disabled"`
	ExpirationTime *time.Time `json:"expiration_time,omitempty"`
}

func (d DeviceIdentity) IsExpired(now time.Time) bool {
	return d.ExpirationTime != nil && !now.UTC().Before(d.ExpirationTime.UTC())
}

// SessionAccessor isolates protocol decoders from concrete session storage & DB pools.
type SessionAccessor interface {
	SessionID() string
	RemoteIP() string
	Protocol() string
	Transport() Transport
	GetDevice() (DeviceIdentity, bool)
	BindDevice(ctx context.Context, uniqueID string) (DeviceIdentity, error)
	GetState(key string) (any, bool)
	SetState(key string, val any)
	DeleteState(key string)
}

// FrameDecoder extracts complete frames from rolling stream buffers.
type FrameDecoder interface {
	ExtractFrame(buf []byte) (frame []byte, consumed int, err error)
}

type DecodeResult struct {
	UniqueID        string
	Positions       []RawPosition
	Response        []byte
	HTTPStatus      int
	HTTPContentType string
	KeepAliveOnly   bool
	CloseAfterWrite bool
	EnqueueFirst    bool
}

type Decoder interface {
	Decode(ctx context.Context, sess SessionAccessor, frame []byte) (DecodeResult, error)
}

type HTTPRequestData struct {
	Method   string
	Path     string
	Query    map[string][]string
	Headers  http.Header
	Body     []byte
	RemoteIP string
}

type HTTPDecoder interface {
	DecodeHTTP(ctx context.Context, sess SessionAccessor, req HTTPRequestData) (DecodeResult, error)
}

type OutboundCommand struct {
	Type        string
	TextChannel bool
	Payload     map[string]any
}

type Protocol interface {
	Name() string
	Transport() Transport
	Port() int
	MaxFrameBytes() int
	NewFrameDecoder() FrameDecoder
	NewDecoder() Decoder
	NewHTTPDecoder() HTTPDecoder
	EncodeCommand(cmd OutboundCommand) ([]byte, error)
}
