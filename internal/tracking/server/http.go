package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"

	"app/internal/config"
	"app/internal/tracking/protocol"
	"app/internal/tracking/session"
)

type httpServer struct {
	proto          protocol.Protocol
	cfg            *config.Config
	logger         *slog.Logger
	limiter        *Limiter
	sessMgr        *session.SessionManager
	sink           PositionSink
	unknownRec     *session.UnknownDeviceRecorder
	metrics        *Metrics
	trustedProxies []netip.Prefix

	ln  net.Listener
	srv *http.Server
}

func newHTTPServer(proto protocol.Protocol, cfg *config.Config, logger *slog.Logger, limiter *Limiter, sessMgr *session.SessionManager, sink PositionSink, unknownRec *session.UnknownDeviceRecorder, metrics *Metrics) *httpServer {
	prefixes := make([]netip.Prefix, 0, len(cfg.IngestTrustedProxies))
	for _, raw := range cfg.IngestTrustedProxies {
		if p, err := netip.ParsePrefix(raw); err == nil {
			prefixes = append(prefixes, p)
		}
	}
	return &httpServer{
		proto:          proto,
		cfg:            cfg,
		logger:         logger,
		limiter:        limiter,
		sessMgr:        sessMgr,
		sink:           sink,
		unknownRec:     unknownRec,
		metrics:        metrics,
		trustedProxies: prefixes,
	}
}

func (s *httpServer) Addr() string {
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

func (s *httpServer) Start(_ context.Context) error {
	addr := fmt.Sprintf("%s:%d", s.cfg.IngestBindAddr, s.proto.Port())
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen http %s (%s): %w", addr, s.proto.Name(), err)
	}
	dec := s.proto.NewHTTPDecoder()
	s.ln = ln
	s.srv = &http.Server{
		Handler:           s.handler(dec),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       s.cfg.IngestFrameTimeout,
		WriteTimeout:      s.cfg.IngestWriteTimeout,
		IdleTimeout:       s.cfg.IngestReadTimeout,
	}
	go func() {
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Warn("http ingest server stopped", "protocol", s.proto.Name(), "err", err)
		}
	}()
	return nil
}

func (s *httpServer) handler(dec protocol.HTTPDecoder) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clientIP := s.extractClientIP(r)
		if !s.limiter.AllowRate(clientIP) {
			s.metrics.IncConnRejected(s.proto.Name())
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, int64(s.cfg.IngestMaxHTTPBodyBytes))
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				s.metrics.IncFrameOverflow(s.proto.Name())
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		sess := session.NewConnSession("http:"+uuid.NewString(), s.proto.Name(), protocol.TransportHTTP, clientIP, s.sessMgr, nil, nil)
		res, err := dec.DecodeHTTP(r.Context(), sess, protocol.HTTPRequestData{
			Method:   r.Method,
			Path:     r.URL.Path,
			Query:    r.URL.Query(),
			Headers:  r.Header.Clone(),
			Body:     body,
			RemoteIP: clientIP,
		})
		if err != nil {
			if errors.Is(err, protocol.ErrUnknownDevice) {
				s.metrics.IncUnknownDevices(s.proto.Name())
				if s.unknownRec != nil {
					s.unknownRec.Record(res.UniqueID, s.proto.Name(), clientIP, body)
				}
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if errors.Is(err, protocol.ErrDeviceDisabled) || errors.Is(err, protocol.ErrDeviceExpired) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			s.metrics.IncFramesError(s.proto.Name())
			status := res.HTTPStatus
			if status == 0 {
				status = http.StatusBadRequest
			}
			if len(res.Response) > 0 {
				ct := res.HTTPContentType
				if ct == "" {
					ct = "text/plain; charset=utf-8"
				}
				w.Header().Set("Content-Type", ct)
				w.WriteHeader(status)
				_, _ = w.Write(res.Response)
				return
			}
			w.WriteHeader(status)
			return
		}

		s.metrics.IncFramesDecoded(s.proto.Name())
		for _, pos := range res.Positions {
			if enqErr := s.sink.Enqueue(r.Context(), pos); enqErr != nil {
				w.Header().Set("Retry-After", "5")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}

		status := res.HTTPStatus
		if status == 0 {
			status = http.StatusOK
		}
		ct := res.HTTPContentType
		if ct == "" {
			ct = "text/plain; charset=utf-8"
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(status)
		if len(res.Response) > 0 {
			_, _ = w.Write(res.Response)
		}
		s.metrics.IncAcksSent(s.proto.Name())
	})
}

func (s *httpServer) isTrusted(ipStr string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return false
	}
	for _, p := range s.trustedProxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// extractClientIP walks X-Forwarded-For from right to left only when RemoteAddr
// belongs to a configured trusted proxy CIDR.
func (s *httpServer) extractClientIP(r *http.Request) string {
	remoteIP := extractHost(r.RemoteAddr)
	if len(s.trustedProxies) == 0 || !s.isTrusted(remoteIP) {
		return remoteIP
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if candidate == "" {
				continue
			}
			if !s.isTrusted(candidate) {
				return candidate
			}
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	return remoteIP
}

func (s *httpServer) Stop(ctx context.Context) {
	if s.srv != nil {
		_ = s.srv.Shutdown(ctx)
	}
}
