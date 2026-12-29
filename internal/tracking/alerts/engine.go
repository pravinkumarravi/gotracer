package alerts

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"app/internal/tracking/alerts/notifiers"
	"app/internal/tracking/pipeline"
)

// Rule describes an active notification rule loaded for evaluation.
type Rule struct {
	ID              uuid.UUID
	OrganizationID  uuid.UUID
	Name            string
	Type            string
	Enabled         bool
	CalendarICal    string
	DeviceID        *uuid.UUID
	GroupID         *uuid.UUID
	GeofenceID      *uuid.UUID
	SpeedLimitKPH   *float64
	Channels        []string
	Recipients      []string
	WebhookURL      string
	WebhookSecret   string // decrypted in memory only
	CooldownSeconds int
}

// Store abstracts persistence needed by Engine, OfflineSweeper, and MaintenanceEvaluator.
type Store interface {
	ListActiveRules(ctx context.Context, orgID uuid.UUID, eventType string) ([]Rule, error)
	InsertEvent(ctx context.Context, ev pipeline.TransitionEvent) (int64, bool, error)
	RecordDelivery(ctx context.Context, orgID uuid.UUID, eventID int64, ruleID uuid.UUID, channel, status, lastErr string, statusCode *int) error
	LookupDeviceNameAndGroups(ctx context.Context, orgID, deviceID uuid.UUID) (name string, groupIDs []uuid.UUID, speedLimitKPH *float64, err error)
}

// CooldownLimiter suppresses duplicate alerts using atomic Redis SET NX EX keys
// (with in-memory fallback when Redis is nil).
type CooldownLimiter struct {
	rdb             redis.UniversalClient
	defaultCooldown time.Duration

	mu  sync.Mutex
	mem map[string]time.Time
}

func NewCooldownLimiter(rdb redis.UniversalClient, defaultCooldown time.Duration) *CooldownLimiter {
	if defaultCooldown < 0 {
		defaultCooldown = 5 * time.Minute
	}
	return &CooldownLimiter{
		rdb:             rdb,
		defaultCooldown: defaultCooldown,
		mem:             make(map[string]time.Time),
	}
}

func (c *CooldownLimiter) Allow(ctx context.Context, ruleID, deviceID uuid.UUID, eventType string, cooldownSec int) bool {
	dur := c.defaultCooldown
	if cooldownSec > 0 {
		dur = time.Duration(cooldownSec) * time.Second
	} else if cooldownSec == 0 && c.defaultCooldown == 0 {
		return true
	}
	if dur <= 0 {
		return true
	}
	key := fmt.Sprintf("alert:cd:%s:%s:%s", ruleID.String(), deviceID.String(), eventType)
	if c.rdb != nil {
		ok, err := c.rdb.SetNX(ctx, key, "1", dur).Result()
		if err == nil {
			return ok
		}
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if exp, exists := c.mem[key]; exists && now.Before(exp) {
		return false
	}
	c.mem[key] = now.Add(dur)
	return true
}

// Engine persists TransitionEvents idempotently, evaluates matching notification rules,
// enforces cooldowns and iCalendar windows, and dispatches deliveries.
type Engine struct {
	store     Store
	cooldown  *CooldownLimiter
	notifiers map[string]notifiers.Notifier
	logger    *slog.Logger
}

func NewEngine(store Store, cooldown *CooldownLimiter, logger *slog.Logger, chans ...notifiers.Notifier) *Engine {
	if logger == nil {
		logger = slog.Default()
	}
	nmap := make(map[string]notifiers.Notifier, len(chans))
	for _, ch := range chans {
		if ch != nil {
			nmap[ch.Channel()] = ch
		}
	}
	return &Engine{
		store:     store,
		cooldown:  cooldown,
		notifiers: nmap,
		logger:    logger,
	}
}

// HandleEvent persists ev and dispatches all matching notification rules.
func (e *Engine) HandleEvent(ctx context.Context, ev pipeline.TransitionEvent) error {
	if ev.EventTime.IsZero() {
		ev.EventTime = time.Now().UTC()
	}
	eventID, inserted, err := e.store.InsertEvent(ctx, ev)
	if err != nil {
		return err
	}
	if !inserted {
		return nil // idempotent duplicate
	}

	rules, err := e.store.ListActiveRules(ctx, ev.OrganizationID, ev.Type)
	if err != nil || len(rules) == 0 {
		return err
	}

	devName, groupIDs, _, _ := e.store.LookupDeviceNameAndGroups(ctx, ev.OrganizationID, ev.DeviceID)
	groupSet := make(map[uuid.UUID]struct{}, len(groupIDs))
	for _, gid := range groupIDs {
		groupSet[gid] = struct{}{}
	}

	for _, rule := range rules {
		if !ruleMatchesScope(rule, ev, groupSet) {
			continue
		}
		if !IsCalendarActive(rule.CalendarICal, ev.EventTime) {
			continue
		}
		if !e.cooldown.Allow(ctx, rule.ID, ev.DeviceID, ev.Type, rule.CooldownSeconds) {
			continue
		}

		payload := notifiers.AlertPayload{
			EventID:        eventID,
			OrganizationID: ev.OrganizationID,
			RuleID:         rule.ID,
			RuleName:       rule.Name,
			DeviceID:       ev.DeviceID,
			DeviceName:     devName,
			Type:           ev.Type,
			EventTime:      ev.EventTime.UTC(),
			Attributes:     ev.Attributes,
			Recipients:     rule.Recipients,
			WebhookURL:     rule.WebhookURL,
			WebhookSecret:  rule.WebhookSecret,
		}

		for _, chName := range rule.Channels {
			n, ok := e.notifiers[chName]
			if !ok {
				_ = e.store.RecordDelivery(ctx, ev.OrganizationID, eventID, rule.ID, chName, "skipped", "channel notifier unavailable", nil)
				continue
			}
			res := n.Send(ctx, payload)
			status := "sent"
			lastErr := ""
			if res.Err != nil {
				status = "failed"
				lastErr = res.Err.Error()
				e.logger.Warn("notification delivery failed", "channel", chName, "rule_id", rule.ID, "event_id", eventID, "err", res.Err)
			}
			_ = e.store.RecordDelivery(ctx, ev.OrganizationID, eventID, rule.ID, chName, status, lastErr, res.StatusCode)
		}
	}
	return nil
}

// EvaluatePositionChecks inspects live telemetry for overspeed and hardware alarms
// and dispatches matching TransitionEvents through HandleEvent.
func (e *Engine) EvaluatePositionChecks(ctx context.Context, pos pipeline.EnrichedPosition) error {
	if pos.OutOfOrder {
		return nil
	}
	if alarm, ok := pos.Attributes["alarm"].(string); ok && alarm != "" {
		_ = e.HandleEvent(ctx, pipeline.TransitionEvent{
			OrganizationID: pos.OrganizationID,
			DeviceID:       pos.DeviceID,
			PositionID:     pos.ID,
			Type:           "alarm",
			EventTime:      pos.FixTime,
			Attributes:     map[string]any{"alarm": alarm},
		})
	}
	_, _, devLimit, _ := e.store.LookupDeviceNameAndGroups(ctx, pos.OrganizationID, pos.DeviceID)
	if devLimit != nil && *devLimit > 0 && pos.SpeedKPH > *devLimit {
		_ = e.HandleEvent(ctx, pipeline.TransitionEvent{
			OrganizationID: pos.OrganizationID,
			DeviceID:       pos.DeviceID,
			PositionID:     pos.ID,
			Type:           "overspeed",
			EventTime:      pos.FixTime,
			Attributes:     map[string]any{"speed_kph": pos.SpeedKPH, "limit_kph": *devLimit},
		})
	} else {
		rules, err := e.store.ListActiveRules(ctx, pos.OrganizationID, "overspeed")
		if err == nil {
			for _, r := range rules {
				if r.SpeedLimitKPH != nil && *r.SpeedLimitKPH > 0 && pos.SpeedKPH > *r.SpeedLimitKPH {
					_ = e.HandleEvent(ctx, pipeline.TransitionEvent{
						OrganizationID: pos.OrganizationID,
						DeviceID:       pos.DeviceID,
						PositionID:     pos.ID,
						Type:           "overspeed",
						EventTime:      pos.FixTime,
						Attributes:     map[string]any{"speed_kph": pos.SpeedKPH, "limit_kph": *r.SpeedLimitKPH},
					})
					break
				}
			}
		}
	}
	return nil
}

func ruleMatchesScope(rule Rule, ev pipeline.TransitionEvent, groupSet map[uuid.UUID]struct{}) bool {
	if rule.DeviceID != nil && *rule.DeviceID != ev.DeviceID {
		return false
	}
	if rule.GroupID != nil {
		if _, ok := groupSet[*rule.GroupID]; !ok {
			return false
		}
	}
	if rule.GeofenceID != nil && ev.GeofenceID != nil && *rule.GeofenceID != *ev.GeofenceID {
		return false
	}
	if rule.GeofenceID != nil && ev.GeofenceID == nil {
		return false
	}
	return true
}
