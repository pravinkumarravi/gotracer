package health

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// CheckFunc executes a single dependency readiness check.
type CheckFunc func(ctx context.Context) error

// CheckResult reports the status and latency of one dependency check.
type CheckResult struct {
	Status    string `json:"status"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// Report is the JSON response envelope returned by liveness and readiness handlers.
type Report struct {
	Status    string                 `json:"status"`
	Timestamp string                 `json:"timestamp"`
	Checks    map[string]CheckResult `json:"checks,omitempty"`
}

// Checker runs named readiness checks concurrently within a bounded timeout.
type Checker struct {
	timeout time.Duration
	checks  map[string]CheckFunc
}

// NewChecker constructs a Checker with the provided per-request timeout and checks.
func NewChecker(timeout time.Duration, checks map[string]CheckFunc) *Checker {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	copied := make(map[string]CheckFunc, len(checks))
	for name, fn := range checks {
		copied[name] = fn
	}
	return &Checker{timeout: timeout, checks: copied}
}

// LiveHandler responds 200 OK when the process is alive.
func (c *Checker) LiveHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, Report{
			Status:    "ok",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		})
	}
}

// ReadyHandler executes all configured checks and returns 200 when all pass or
// 503 Service Unavailable when any check fails.
func (c *Checker) ReadyHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), c.timeout)
		defer cancel()

		results := make(map[string]CheckResult, len(c.checks))
		var mu sync.Mutex
		var wg sync.WaitGroup
		healthy := true

		for name, fn := range c.checks {
			wg.Add(1)
			go func(name string, fn CheckFunc) {
				defer wg.Done()
				start := time.Now()
				err := fn(ctx)
				res := CheckResult{
					Status:    "ok",
					LatencyMS: time.Since(start).Milliseconds(),
				}
				if err != nil {
					res.Status = "fail"
					res.Error = "dependency check failed"
				}
				mu.Lock()
				results[name] = res
				if err != nil {
					healthy = false
				}
				mu.Unlock()
			}(name, fn)
		}
		wg.Wait()

		status := "ok"
		code := http.StatusOK
		if !healthy {
			status = "degraded"
			code = http.StatusServiceUnavailable
		}

		writeJSON(w, code, Report{
			Status:    status,
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			Checks:    results,
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
