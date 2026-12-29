package pipeline

var carryForwardKeys = []string{"ignition", "batteryLevel", "power", "odometer"}

// CarryForwardAttributes copies selected sticky attributes from state.LastAttrs
// into pos.Attributes when absent on the incoming packet (never for out-of-order replays).
func CarryForwardAttributes(pos *EnrichedPosition, state DeviceState) {
	if pos.OutOfOrder || len(state.LastAttrs) == 0 {
		return
	}
	if pos.Attributes == nil {
		pos.Attributes = make(map[string]any)
	}
	for _, key := range carryForwardKeys {
		if _, exists := pos.Attributes[key]; exists {
			continue
		}
		if prev, ok := state.LastAttrs[key]; ok {
			pos.Attributes[key] = prev
		}
	}
}
