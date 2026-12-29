package pipeline

import (
	"time"
)

// EvaluateMotion updates motion state using hardware override or speed/dwell hysteresis
// and returns a TransitionEvent ("deviceMoving" / "deviceStopped") when changed.
func EvaluateMotion(pos *EnrichedPosition, state *DeviceState, speedThresholdKPH float64, stopDelay time.Duration) *TransitionEvent {
	if pos.OutOfOrder {
		return nil
	}
	if speedThresholdKPH <= 0 {
		speedThresholdKPH = 2.0
	}

	var moving bool
	if hwMotion, ok := asBool(pos.Attributes["motion"]); ok {
		moving = hwMotion
	} else {
		moving = pos.SpeedKPH >= speedThresholdKPH
	}

	prev := state.Motion
	if moving == prev {
		pos.Attributes["motion"] = moving
		if !moving && state.MotionSince.IsZero() {
			state.MotionSince = pos.FixTime
		}
		return nil
	}

	// Dwell hysteresis before declaring stopped.
	if !moving && stopDelay > 0 {
		if state.MotionSince.IsZero() {
			state.MotionSince = pos.FixTime
			pos.Attributes["motion"] = prev
			return nil
		}
		if pos.FixTime.Sub(state.MotionSince) < stopDelay {
			pos.Attributes["motion"] = prev
			return nil
		}
	}

	state.Motion = moving
	state.MotionSince = pos.FixTime
	pos.Attributes["motion"] = moving

	evType := "deviceStopped"
	if moving {
		evType = "deviceMoving"
	}
	return &TransitionEvent{
		OrganizationID: pos.OrganizationID,
		DeviceID:       pos.DeviceID,
		Type:           evType,
		EventTime:      pos.FixTime,
		Attributes:     map[string]any{"speed_kph": pos.SpeedKPH},
	}
}
