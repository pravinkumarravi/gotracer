package pipeline

import (
	"time"
)

// EvaluateEngineHours accumulates chronological ignition runtime (capped at maxGap)
// and emits ignitionOn / ignitionOff transition events.
func EvaluateEngineHours(pos *EnrichedPosition, state *DeviceState, maxGap time.Duration) *TransitionEvent {
	if pos.OutOfOrder {
		pos.EngineHoursMS = state.EngineHoursMS
		return nil
	}
	if maxGap <= 0 {
		maxGap = 6 * time.Hour
	}

	curIg, hasIg := asBool(pos.Attributes["ignition"])
	if !hasIg {
		pos.EngineHoursMS = state.EngineHoursMS
		pos.Attributes["hours"] = state.EngineHoursMS
		return nil
	}

	var ev *TransitionEvent
	if state.Ignition != nil {
		if *state.Ignition && !state.LastFixTime.IsZero() {
			gap := pos.FixTime.Sub(state.LastFixTime)
			if gap > 0 && gap <= maxGap {
				state.EngineHoursMS += gap.Milliseconds()
			}
		}
		if *state.Ignition != curIg {
			evType := "ignitionOff"
			if curIg {
				evType = "ignitionOn"
			}
			ev = &TransitionEvent{
				OrganizationID: pos.OrganizationID,
				DeviceID:       pos.DeviceID,
				Type:           evType,
				EventTime:      pos.FixTime,
			}
		}
	}

	val := curIg
	state.Ignition = &val
	pos.EngineHoursMS = state.EngineHoursMS
	pos.Attributes["hours"] = state.EngineHoursMS
	return ev
}
