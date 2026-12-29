package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

var (
	ErrGlobalLimit = errors.New("global_limit")
	ErrRateLimit   = errors.New("rate_limit")
	ErrIPLimit     = errors.New("ip_limit")
)

type ipEntry struct {
	activeTCP int
	rl        *rate.Limiter
	lastSeen  time.Time
}

// Limiter enforces global concurrency, per-IP active TCP caps, and per-IP
// connection rate limiting with periodic idle entry eviction.
type Limiter struct {
	sem        chan struct{}
	maxPerIP   int
	rps        rate.Limit
	burst      int
	mu         sync.Mutex
	ips        map[string]*ipEntry
	sweepEvery time.Duration
	idleTTL    time.Duration
}

func NewLimiter(maxGlobal, maxPerIP int, rps float64, burst int) *Limiter {
	if maxGlobal < 1 {
		maxGlobal = 1000
	}
	if maxPerIP < 1 {
		maxPerIP = 200
	}
	if rps <= 0 {
		rps = 50
	}
	if burst < 1 {
		burst = 100
	}
	return &Limiter{
		sem:        make(chan struct{}, maxGlobal),
		maxPerIP:   maxPerIP,
		rps:        rate.Limit(rps),
		burst:      burst,
		ips:        make(map[string]*ipEntry),
		sweepEvery: 60 * time.Second,
		idleTTL:    5 * time.Minute,
	}
}

func (l *Limiter) StartSweeper(ctx context.Context) {
	go func() {
		t := time.NewTicker(l.sweepEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				l.Sweep(time.Now())
			}
		}
	}()
}

// Sweep removes idle per-IP entries older than idleTTL.
func (l *Limiter) Sweep(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	removed := 0
	for ip, e := range l.ips {
		if e.activeTCP == 0 && now.Sub(e.lastSeen) > l.idleTTL {
			delete(l.ips, ip)
			removed++
		}
	}
	return removed
}

func (l *Limiter) AllowRate(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entryLocked(ip)
	e.lastSeen = time.Now()
	return e.rl.Allow()
}

func (l *Limiter) AcquireTCP(ip string) (func(), error) {
	select {
	case l.sem <- struct{}{}:
	default:
		return nil, ErrGlobalLimit
	}

	l.mu.Lock()
	e := l.entryLocked(ip)
	e.lastSeen = time.Now()
	if !e.rl.Allow() {
		l.mu.Unlock()
		<-l.sem
		return nil, ErrRateLimit
	}
	if e.activeTCP >= l.maxPerIP {
		l.mu.Unlock()
		<-l.sem
		return nil, ErrIPLimit
	}
	e.activeTCP++
	l.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			if cur, ok := l.ips[ip]; ok && cur.activeTCP > 0 {
				cur.activeTCP--
				cur.lastSeen = time.Now()
			}
			l.mu.Unlock()
			<-l.sem
		})
	}, nil
}

func (l *Limiter) entryLocked(ip string) *ipEntry {
	e, ok := l.ips[ip]
	if !ok {
		e = &ipEntry{rl: rate.NewLimiter(l.rps, l.burst)}
		l.ips[ip] = e
	}
	return e
}
