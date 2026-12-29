package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"app/internal/config"
	"app/internal/tracking/protocol"
	"app/internal/tracking/session"
)

type udpPacket struct {
	addr net.Addr
	data []byte
	buf  *[]byte
}

type udpServer struct {
	proto      protocol.Protocol
	cfg        *config.Config
	logger     *slog.Logger
	limiter    *Limiter
	sessMgr    *session.SessionManager
	sink       PositionSink
	unknownRec *session.UnknownDeviceRecorder
	metrics    *Metrics

	pc     net.PacketConn
	pool   sync.Pool
	jobs   chan udpPacket
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func newUDPServer(proto protocol.Protocol, cfg *config.Config, logger *slog.Logger, limiter *Limiter, sessMgr *session.SessionManager, sink PositionSink, unknownRec *session.UnknownDeviceRecorder, metrics *Metrics) *udpServer {
	maxSize := max(proto.MaxFrameBytes(), cfg.IngestMaxFrameBytes)
	s := &udpServer{
		proto:      proto,
		cfg:        cfg,
		logger:     logger,
		limiter:    limiter,
		sessMgr:    sessMgr,
		sink:       sink,
		unknownRec: unknownRec,
		metrics:    metrics,
		jobs:       make(chan udpPacket, cfg.IngestUDPQueueSize),
	}
	s.pool = sync.Pool{
		New: func() any {
			b := make([]byte, maxSize)
			return &b
		},
	}
	return s
}

func (s *udpServer) Addr() string {
	if s.pc == nil {
		return ""
	}
	return s.pc.LocalAddr().String()
}

func (s *udpServer) Start(parentCtx context.Context) error {
	addr := fmt.Sprintf("%s:%d", s.cfg.IngestBindAddr, s.proto.Port())
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return fmt.Errorf("listen udp %s (%s): %w", addr, s.proto.Name(), err)
	}
	ctx, cancel := context.WithCancel(parentCtx)
	s.pc = pc
	s.cancel = cancel

	dec := s.proto.NewDecoder()
	for range s.cfg.IngestUDPWorkers {
		s.wg.Add(1)
		go s.workerLoop(ctx, dec)
	}

	s.wg.Add(1)
	go s.readLoop(ctx)

	s.wg.Add(1)
	go s.reapLoop(ctx)
	return nil
}

func (s *udpServer) readLoop(ctx context.Context) {
	defer s.wg.Done()
	defer close(s.jobs)
	for {
		bufPtr := s.pool.Get().(*[]byte)
		n, addr, err := s.pc.ReadFrom(*bufPtr)
		if err != nil {
			s.pool.Put(bufPtr)
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			s.logger.Warn("udp read error", "protocol", s.proto.Name(), "err", err)
			continue
		}
		pkt := udpPacket{addr: addr, data: (*bufPtr)[:n], buf: bufPtr}
		select {
		case s.jobs <- pkt:
		default:
			s.pool.Put(bufPtr)
			s.metrics.IncPositionsDropped(s.proto.Name())
		}
	}
}

func (s *udpServer) workerLoop(ctx context.Context, dec protocol.Decoder) {
	defer s.wg.Done()
	for pkt := range s.jobs {
		remoteIP := extractHost(pkt.addr.String())
		if !s.limiter.AllowRate(remoteIP) {
			s.metrics.IncConnRejected(s.proto.Name())
			s.pool.Put(pkt.buf)
			continue
		}

		sessID := fmt.Sprintf("udp:%s:%s", s.proto.Name(), pkt.addr.String())
		sess, ok := s.sessMgr.GetByID(sessID)
		if !ok {
			addrCopy := pkt.addr
			sess = session.NewConnSession(sessID, s.proto.Name(), protocol.TransportUDP, remoteIP, s.sessMgr,
				func(data []byte) error {
					_, err := s.pc.WriteTo(data, addrCopy)
					return err
				},
				nil,
			)
			s.sessMgr.Register(sess)
		}
		sess.Touch()

		res, err := dec.Decode(ctx, sess, pkt.data)
		if err != nil {
			if errors.Is(err, protocol.ErrUnknownDevice) {
				s.metrics.IncUnknownDevices(s.proto.Name())
				if s.unknownRec != nil {
					s.unknownRec.Record(res.UniqueID, s.proto.Name(), remoteIP, pkt.data)
				}
			} else {
				s.metrics.IncFramesError(s.proto.Name())
			}
			s.pool.Put(pkt.buf)
			continue
		}

		s.metrics.IncFramesDecoded(s.proto.Name())
		if res.EnqueueFirst && len(res.Positions) > 0 {
			failed := false
			for _, pos := range res.Positions {
				if enqErr := s.sink.Enqueue(ctx, pos); enqErr != nil {
					failed = true
					break
				}
			}
			if failed {
				s.pool.Put(pkt.buf)
				continue
			}
		}
		if len(res.Response) > 0 {
			if wErr := sess.Write(res.Response); wErr == nil {
				s.metrics.IncAcksSent(s.proto.Name())
			}
		}
		if !res.EnqueueFirst {
			for _, pos := range res.Positions {
				_ = s.sink.Enqueue(ctx, pos)
			}
		}
		s.pool.Put(pkt.buf)
	}
}

func (s *udpServer) reapLoop(ctx context.Context) {
	defer s.wg.Done()
	interval := max(s.cfg.IngestReadTimeout/2, 50*time.Millisecond)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sessMgr.ReapIdleUDP(s.cfg.IngestReadTimeout)
		}
	}
}

func (s *udpServer) Stop(_ context.Context) {
	if s.cancel != nil {
		s.cancel()
	}
	if s.pc != nil {
		_ = s.pc.Close()
	}
	s.wg.Wait()
}
