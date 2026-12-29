package protocol

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

type transportPort struct {
	transport Transport
	port      int
}

// Registry stores registered tracker protocols guarded by RWMutex.
type Registry struct {
	mu      sync.RWMutex
	byName  map[string]Protocol
	byBound map[transportPort]string
}

func NewRegistry() *Registry {
	return &Registry{
		byName:  make(map[string]Protocol),
		byBound: make(map[transportPort]string),
	}
}

func (r *Registry) Register(p Protocol) error {
	if p == nil {
		return fmt.Errorf("cannot register nil protocol")
	}
	name := strings.ToLower(strings.TrimSpace(p.Name()))
	if name == "" {
		return fmt.Errorf("protocol name must not be empty")
	}
	tr := p.Transport()
	if tr != TransportTCP && tr != TransportUDP && tr != TransportHTTP {
		return fmt.Errorf("invalid transport %q for protocol %q", tr, name)
	}
	port := p.Port()
	if port < 0 || port > 65535 {
		return fmt.Errorf("invalid port %d for protocol %q", port, name)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.byName[name]; exists {
		return fmt.Errorf("protocol %q is already registered", name)
	}
	if port > 0 {
		key := transportPort{transport: tr, port: port}
		if prev, exists := r.byBound[key]; exists {
			return fmt.Errorf("port collision: %s:%d already bound by %q", tr, port, prev)
		}
		r.byBound[key] = name
	}
	r.byName[name] = p
	return nil
}

func (r *Registry) Get(name string) (Protocol, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.byName[strings.ToLower(strings.TrimSpace(name))]
	return p, ok
}

func (r *Registry) All() []Protocol {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.byName))
	for name := range r.byName {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Protocol, 0, len(names))
	for _, name := range names {
		out = append(out, r.byName[name])
	}
	return out
}

// FilterRegistered returns protocols whose names match allowlist (preserving
// deterministic order) plus any allowlisted names not yet registered.
func (r *Registry) FilterRegistered(allowlist []string) (enabled []Protocol, missing []string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(allowlist) == 0 {
		return r.allLocked(), nil
	}
	seen := make(map[string]struct{}, len(allowlist))
	for _, raw := range allowlist {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		if p, ok := r.byName[name]; ok {
			enabled = append(enabled, p)
		} else {
			missing = append(missing, name)
		}
	}
	sort.Slice(enabled, func(i, j int) bool { return enabled[i].Name() < enabled[j].Name() })
	sort.Strings(missing)
	return enabled, missing
}

func (r *Registry) allLocked() []Protocol {
	names := make([]string, 0, len(r.byName))
	for name := range r.byName {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Protocol, 0, len(names))
	for _, name := range names {
		out = append(out, r.byName[name])
	}
	return out
}
