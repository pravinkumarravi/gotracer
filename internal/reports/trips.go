package reports

import (
	"app/internal/geo"
)

func isMoving(pt PositionPoint, speedThreshold float64) bool {
	if pt.Motion != nil {
		return *pt.Motion
	}
	return pt.SpeedKPH >= speedThreshold
}

// SegmentTripsAndStops splits chronologically ordered positions into deterministic
// Trip and Stop records.
func SegmentTripsAndStops(positions []PositionPoint, cfg SegmentConfig) ([]Trip, []Stop) {
	if cfg.SpeedThresholdKPH <= 0 {
		cfg.SpeedThresholdKPH = 2.0
	}
	if len(positions) < 2 {
		return []Trip{}, []Stop{}
	}

	trips := []Trip{}
	stops := []Stop{}

	stateMoving := isMoving(positions[0], cfg.SpeedThresholdKPH)
	segStart := 0
	segDist := 0.0
	segMaxSpeed := positions[0].SpeedKPH

	closeSegment := func(endIdx int) {
		startPt := positions[segStart]
		endPt := positions[endIdx]
		dur := endPt.FixTime.Sub(startPt.FixTime)
		if dur <= 0 {
			return
		}
		if stateMoving {
			if dur >= cfg.MinTripDuration && segDist >= cfg.MinTripDistanceM {
				avg := 0.0
				if hours := dur.Hours(); hours > 0 {
					avg = (segDist / 1000.0) / hours
				}
				trips = append(trips, Trip{
					DeviceID:     startPt.DeviceID,
					DriverID:     startPt.DriverID,
					StartTime:    startPt.FixTime.UTC(),
					EndTime:      endPt.FixTime.UTC(),
					DurationSec:  int64(dur.Seconds()),
					DistanceM:    segDist,
					AvgSpeedKPH:  avg,
					MaxSpeedKPH:  segMaxSpeed,
					StartLat:     startPt.Latitude,
					StartLon:     startPt.Longitude,
					EndLat:       endPt.Latitude,
					EndLon:       endPt.Longitude,
					StartAddress: startPt.Address,
					EndAddress:   endPt.Address,
				})
			}
		} else {
			if dur >= cfg.MinStopDuration {
				stops = append(stops, Stop{
					DeviceID:    startPt.DeviceID,
					StartTime:   startPt.FixTime.UTC(),
					EndTime:     endPt.FixTime.UTC(),
					DurationSec: int64(dur.Seconds()),
					Latitude:    startPt.Latitude,
					Longitude:   startPt.Longitude,
					Address:     startPt.Address,
				})
			}
		}
	}

	for i := 1; i < len(positions); i++ {
		prev := positions[i-1]
		cur := positions[i]
		moving := isMoving(cur, cfg.SpeedThresholdKPH)
		stepDist := geo.HaversineMeters(prev.Latitude, prev.Longitude, cur.Latitude, cur.Longitude)

		if moving == stateMoving {
			if stateMoving {
				segDist += stepDist
				if cur.SpeedKPH > segMaxSpeed {
					segMaxSpeed = cur.SpeedKPH
				}
			}
			continue
		}

		closeSegment(i - 1)
		stateMoving = moving
		segStart = i
		segDist = 0
		segMaxSpeed = cur.SpeedKPH
	}
	closeSegment(len(positions) - 1)

	return trips, stops
}
