package reports

import (
	"github.com/google/uuid"

	"app/internal/geo"
)

// BuildSummary computes aggregate distance, speed, engine hours, and event counts for one device.
func BuildSummary(deviceID uuid.UUID, deviceName string, positions []PositionPoint, overspeedCount, eventsCount int64) Summary {
	s := Summary{
		DeviceID:       deviceID,
		DeviceName:     deviceName,
		OverspeedCount: overspeedCount,
		EventsCount:    eventsCount,
		PointsCount:    len(positions),
	}
	if len(positions) == 0 {
		return s
	}

	var (
		speedSum   float64
		speedCount int
		minHours   = positions[0].HoursMS
		maxHours   = positions[0].HoursMS
	)
	for i, pt := range positions {
		if pt.SpeedKPH > s.MaxSpeedKPH {
			s.MaxSpeedKPH = pt.SpeedKPH
		}
		if pt.SpeedKPH > 0 {
			speedSum += pt.SpeedKPH
			speedCount++
		}
		if i > 0 {
			prev := positions[i-1]
			s.DistanceM += geo.HaversineMeters(prev.Latitude, prev.Longitude, pt.Latitude, pt.Longitude)
		}
		if pt.HoursMS < minHours {
			minHours = pt.HoursMS
		}
		if pt.HoursMS > maxHours {
			maxHours = pt.HoursMS
		}
	}
	if speedCount > 0 {
		s.AvgSpeedKPH = speedSum / float64(speedCount)
	}
	if maxHours > minHours {
		s.EngineHoursMS = maxHours - minHours
	}
	return s
}
