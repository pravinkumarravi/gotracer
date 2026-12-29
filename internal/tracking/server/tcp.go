package server

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/google/uuid"

	"app/internal/config"
	"app/internal/tracking/protocol"
	"app/internal/tracking/session"
)

var tcpReadPool = sync.Pool{
	New: func() any {
		b := make([]byte, 4096)
		return &b
	},
}

type tcpServer struct {
	proto      protocol.Protocol
	cfg        *config.Config
	logger     *slog.Logger
	limiter    *Limiter
	sessMgr    *session.SessionManager
	sink       PositionSink
	unknownRec *session.UnknownDeviceRecorder
	metrics    *Metrics

	ln     net.Listener
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func newTCPServer(proto protocol.Protocol, cfg *config.Config, logger *slog.Logger, limiter *Limiter, sessMgr *session.SessionManager, sink PositionSink, unknownRec *session.UnknownDeviceRecorder, metrics *Metrics) *tcpServer {
	return &tcpServer{
		proto:      proto,
		cfg:        cfg,
		logger:     logger,
		limiter:    limiter,
		sessMgr:    sessMgr,
		sink:       sink,
		unknownRec: unknownRec,
		metrics:    metrics,
		conns:      make(map[net.Conn]struct{}),
	}
}

func (s *tcpServer) Addr() string {
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

func (s *tcpServer) Start(parentCtx context.Context) error {
	addr := fmt.Sprintf("%s:%d", s.cfg.IngestBindAddr, s.proto.Port())
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen tcp %s (%s): %w", addr, s.proto.Name(), err)
	}
	ctx, cancel := context.WithCancel(parentCtx)
	s.ln = ln
	s.cancel = cancel

	s.wg.Add(1)
	go s.acceptLoop(ctx)
	return nil
}

func (s *tcpServer) acceptLoop(ctx context.Context) {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			s.logger.Warn("tcp accept error", "protocol", s.proto.Name(), "err", err)
			continue
		}

		remoteIP := extractHost(conn.RemoteAddr().String())
		release, limitErr := s.limiter.AcquireTCP(remoteIP)
		if limitErr != nil {
			s.metrics.IncConnRejected(s.proto.Name())
			s.logger.Debug("tcp connection rejected", "protocol", s.proto.Name(), "remote_ip", remoteIP, "reason", limitErr)
			_ = conn.Close()
			continue
		}

		s.mu.Lock()
		s.conns[conn] = struct{}{}
		s.mu.Unlock()

		s.metrics.IncConnAccepted(s.proto.Name())
		s.metrics.IncConnActive(s.proto.Name(), 1)
		s.wg.Add(1)
		go s.handleConn(ctx, conn, remoteIP, release)
	}
}

func (s *tcpServer) handleConn(ctx context.Context, conn net.Conn, remoteIP string, release func()) {
	defer s.wg.Done()
	defer release()
	defer s.metrics.IncConnActive(s.proto.Name(), -1)
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
		_ = conn.Close()
	}()

	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
		_ = tc.SetNoDelay(true)
	}

	sessID := uuid.NewString()
	sess := session.NewConnSession(sessID, s.proto.Name(), protocol.TransportTCP, remoteIP, s.sessMgr,
		func(data []byte) error {
			_ = conn.SetWriteDeadline(time.Now().Add(s.cfg.IngestWriteTimeout))
			_, err := conn.Write(data)
			return err
		},
		conn.Close,
	)
	s.sessMgr.Register(sess)
	defer s.sessMgr.Unregister(sess)

	frameDec := s.proto.NewFrameDecoder()
	dec := s.proto.NewDecoder()
	maxBuf := max(s.proto.MaxFrameBytes(), s.cfg.IngestMaxFrameBytes)

	tmpPtr := tcpReadPool.Get().(*[]byte)
	tmp := *tmpPtr
	defer tcpReadPool.Put(tmpPtr)

	accum := make([]byte, 0, 1024)
	for {
		if ctx.Err() != nil {
			return
		}
		if len(accum) == 0 {
			_ = conn.SetReadDeadline(time.Now().Add(s.cfg.IngestReadTimeout))
		} else {
			_ = conn.SetReadDeadline(time.Now().Add(s.cfg.IngestFrameTimeout))
		}

		n, readErr := conn.Read(tmp)
		if n > 0 {
			accum = append(accum, tmp[:n]...)

			for len(accum) > 0 {
				frame, consumed, fErr := frameDec.ExtractFrame(accum)
				if fErr != nil {
					if errors.Is(fErr, protocol.ErrFrameTooLarge) {
						s.metrics.IncFrameOverflow(s.proto.Name())
						s.logger.Warn("tcp frame overflow", "protocol", s.proto.Name(), "remote_ip", remoteIP, "limit", maxBuf)
					} else {
						s.metrics.IncFramesError(s.proto.Name())
						preview := accum
						if len(preview) > 64 {
							preview = preview[:64]
						}
						s.logger.Debug("tcp frame error", "protocol", s.proto.Name(), "remote_ip", remoteIP, "hex", hex.EncodeToString(preview), "err", fErr)
					}
					return
				}
				if frame == nil || consumed == 0 {
					break
				}
				// Shift unread tail to front to keep backing array bounded.
				rem := copy(accum, accum[consumed:])
				accum = accum[:rem]

				sess.Touch()
				res, dErr := dec.Decode(ctx, sess, frame)
				if dErr != nil {
					if errors.Is(dErr, protocol.ErrUnknownDevice) {
						s.metrics.IncUnknownDevices(s.proto.Name())
						if s.unknownRec != nil {
							s.unknownRec.Record(res.UniqueID, s.proto.Name(), remoteIP, frame)
						}
						if len(res.Response) > 0 {
							_ = sess.Write(res.Response)
						}
						return
					}
					if errors.Is(dErr, protocol.ErrDeviceDisabled) || errors.Is(dErr, protocol.ErrDeviceExpired) {
						s.logger.Debug("device rejected", "protocol", s.proto.Name(), "remote_ip", remoteIP, "err", dErr)
						if len(res.Response) > 0 {
							_ = sess.Write(res.Response)
						}
						return
					}
					s.metrics.IncFramesError(s.proto.Name())
					s.logger.Debug("tcp decode error", "protocol", s.proto.Name(), "remote_ip", remoteIP, "err", dErr)
					return
				}

				s.metrics.IncFramesDecoded(s.proto.Name())

				if res.EnqueueFirst && len(res.Positions) > 0 {
					if err := s.enqueueAll(ctx, res.Positions); err != nil {
						return
					}
				}
				if len(res.Response) > 0 {
					if wErr := sess.Write(res.Response); wErr != nil {
						return
					}
					s.metrics.IncAcksSent(s.proto.Name())
				}
				if !res.EnqueueFirst && len(res.Positions) > 0 {
					_ = s.enqueueAll(ctx, res.Positions)
				}
				if res.CloseAfterWrite {
					return
				}
			}

			// Enforce rolling buffer cap only on the remaining incomplete frame bytes.
			if len(accum) > maxBuf {
				s.metrics.IncFrameOverflow(s.proto.Name())
				s.logger.Warn("tcp frame overflow", "protocol", s.proto.Name(), "remote_ip", remoteIP, "limit", maxBuf)
				return
			}
		}

		if readErr != nil {
			if !errors.Is(readErr, io.EOF) && !errors.Is(readErr, net.ErrClosed) {
				s.logger.Debug("tcp read ended", "protocol", s.proto.Name(), "remote_ip", remoteIP, "err", readErr)
			}
			return
		}
	}
}

func (s *tcpServer) enqueueAll(ctx context.Context, positions []protocol.RawPosition) error {
	for _, pos := range positions {
		if err := s.sink.Enqueue(ctx, pos); err != nil {
			return err
		}
	}
	return nil
}

func (s *tcpServer) Stop(ctx context.Context) {
	if s.cancel != nil {
		s.cancel()
	}
	if s.ln != nil {
		_ = s.ln.Close()
	}
	s.mu.Lock()
	for conn := range s.conns {
		_ = conn.SetReadDeadline(time.Now())
	}
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		s.mu.Lock()
		for conn := range s.conns {
			_ = conn.Close()
		}
		s.mu.Unlock()
		<-done
	}
}

func extractHost(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}
