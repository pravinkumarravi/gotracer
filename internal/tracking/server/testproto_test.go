package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"app/internal/tracking/protocol"
)

type lineJSONMessage struct {
	Type  string  `json:"type"`
	ID    string  `json:"id"`
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Speed float64 `json:"speed"`
	Seq   int     `json:"seq"`
	TS    string  `json:"ts"`
}

type lineJSONProto struct {
	name         string
	transport    protocol.Transport
	port         int
	maxBytes     int
	enqueueFirst bool
}

func (p lineJSONProto) Name() string                  { return p.name }
func (p lineJSONProto) Transport() protocol.Transport { return p.transport }
func (p lineJSONProto) Port() int                     { return p.port }
func (p lineJSONProto) MaxFrameBytes() int            { return p.maxBytes }
func (p lineJSONProto) NewFrameDecoder() protocol.FrameDecoder {
	if p.transport == protocol.TransportTCP {
		return protocol.NewLineFrameDecoder(p.maxBytes)
	}
	return nil
}
func (p lineJSONProto) NewDecoder() protocol.Decoder {
	if p.transport == protocol.TransportHTTP {
		return nil
	}
	return lineJSONDecoder{enqueueFirst: p.enqueueFirst}
}
func (p lineJSONProto) NewHTTPDecoder() protocol.HTTPDecoder {
	if p.transport != protocol.TransportHTTP {
		return nil
	}
	return lineJSONHTTPDecoder{enqueueFirst: p.enqueueFirst}
}
func (p lineJSONProto) EncodeCommand(cmd protocol.OutboundCommand) ([]byte, error) {
	b, err := json.Marshal(map[string]any{"type": "cmd", "cmd": cmd.Type})
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

type lineJSONDecoder struct{ enqueueFirst bool }

func (d lineJSONDecoder) Decode(ctx context.Context, sess protocol.SessionAccessor, frame []byte) (protocol.DecodeResult, error) {
	var msg lineJSONMessage
	if err := json.Unmarshal(frame, &msg); err != nil {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	switch msg.Type {
	case "login":
		if _, err := sess.BindDevice(ctx, msg.ID); err != nil {
			return protocol.DecodeResult{UniqueID: msg.ID}, err
		}
		return protocol.DecodeResult{
			Response:      []byte(`{"ok":true,"type":"login"}` + "\n"),
			KeepAliveOnly: true,
		}, nil
	case "pos":
		dev, ok := sess.GetDevice()
		if !ok {
			return protocol.DecodeResult{}, errors.New("not logged in")
		}
		ft := time.Now().UTC()
		if msg.TS != "" {
			if parsed, err := time.Parse(time.RFC3339, msg.TS); err == nil {
				ft = parsed.UTC()
			}
		}
		return protocol.DecodeResult{
			EnqueueFirst: d.enqueueFirst,
			Positions: []protocol.RawPosition{{
				OrganizationID: dev.OrganizationID,
				DeviceID:       dev.ID,
				UniqueID:       dev.UniqueID,
				Protocol:       sess.Protocol(),
				RemoteIP:       sess.RemoteIP(),
				ServerTime:     time.Now().UTC(),
				DeviceTime:     ft,
				FixTime:        ft,
				Valid:          true,
				Latitude:       msg.Lat,
				Longitude:      msg.Lon,
				SpeedKPH:       msg.Speed,
			}},
			Response: []byte(fmt.Sprintf("{\"ok\":true,\"seq\":%d}\n", msg.Seq)),
		}, nil
	default:
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
}

type lineJSONHTTPDecoder struct{ enqueueFirst bool }

func (d lineJSONHTTPDecoder) DecodeHTTP(ctx context.Context, sess protocol.SessionAccessor, req protocol.HTTPRequestData) (protocol.DecodeResult, error) {
	ids := req.Query["id"]
	if len(ids) == 0 {
		return protocol.DecodeResult{}, protocol.ErrInvalidFrame
	}
	dev, err := sess.BindDevice(ctx, ids[0])
	if err != nil {
		return protocol.DecodeResult{UniqueID: ids[0]}, err
	}
	return protocol.DecodeResult{
		EnqueueFirst: d.enqueueFirst,
		Positions: []protocol.RawPosition{{
			OrganizationID: dev.OrganizationID,
			DeviceID:       dev.ID,
			UniqueID:       dev.UniqueID,
			Protocol:       sess.Protocol(),
			RemoteIP:       req.RemoteIP,
			ServerTime:     time.Now().UTC(),
			DeviceTime:     time.Now().UTC(),
			FixTime:        time.Now().UTC(),
			Valid:          true,
			Latitude:       13.08,
			Longitude:      80.27,
		}},
		HTTPStatus: 200,
		Response:   []byte("ok"),
	}, nil
}
