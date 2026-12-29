package register

import (
	"app/internal/config"
	"app/internal/tracking/protocol"
	"app/internal/tracking/protocol/gt06"
	"app/internal/tracking/protocol/h02"
	"app/internal/tracking/protocol/osmand"
	"app/internal/tracking/protocol/teltonika"
)

// RegisterAll registers every built-in GPS tracker protocol with reg using cfg.
func RegisterAll(reg *protocol.Registry, cfg *config.Config) error {
	protos := []protocol.Protocol{
		osmand.New(cfg.OsmAndPort, cfg.IngestMaxHTTPBodyBytes, cfg.OsmAndRequireSecret, cfg.OsmAndSharedSecret),
		gt06.New(cfg.GT06Port, cfg.IngestMaxFrameBytes, cfg.GT06TZOffset),
		teltonika.New(cfg.TeltonikaPort, cfg.IngestMaxFrameBytes),
		h02.NewTCP(cfg.H02Port, cfg.IngestMaxFrameBytes, cfg.H02AckEnabled),
		h02.NewUDP(cfg.H02Port, cfg.IngestMaxFrameBytes, cfg.H02AckEnabled),
	}
	for _, p := range protos {
		if err := reg.Register(p); err != nil {
			return err
		}
	}
	return nil
}
