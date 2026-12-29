package pipeline

import (
	"app/internal/geo"
)

const stationaryDriftFloorM = 3.0

// ComputeDistance computes Haversine step delta in meters and updates cumulative
// totalDistance with anti-spike jump protection (maxJumpSpeedKPH).
func ComputeDistance(pos *EnrichedPosition, state *DeviceState, maxJumpSpeedKPH float64) {
	if pos.Attributes == nil {
		pos.Attributes = make(map[string]any)
	}
	if pos.OutOfOrder || state.LastFixTime.IsZero() || !pos.Valid || !state.LastValid {
		pos.DistanceDeltaM = 0
		pos.TotalDistanceM = state.TotalDistanceM
		pos.Attributes["distance"] = 0.0
		pos.Attributes["totalDistance"] = state.TotalDistanceM
		return
	}

	deltaM := geo.HaversineMeters(state.LastLat, state.LastLon, pos.Latitude, pos.Longitude)
	if deltaM < stationaryDriftFloorM && pos.SpeedKPH < 2.0 {
		deltaM = 0
	}

	elapsedSec := pos.FixTime.Sub(state.LastFixTime).Seconds()
	if maxJumpSpeedKPH > 0 && elapsedSec > 0 {
		impliedKPH := (deltaM / elapsedSec) * 3.6
		if impliedKPH > maxJumpSpeedKPH {
			pos.Attributes["distanceJumpRejected"] = true
			deltaM = 0
		}
	}

	pos.DistanceDeltaM = deltaM
	pos.TotalDistanceM = state.TotalDistanceM + deltaM
	pos.Attributes["distance"] = deltaM
	pos.Attributes["totalDistance"] = pos.TotalDistanceM
}
