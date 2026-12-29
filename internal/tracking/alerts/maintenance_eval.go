package alerts

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"

	"app/internal/tracking/pipeline"
)

// MaintenanceAssignment represents a maintenance schedule linked to a device.
type MaintenanceAssignment struct {
	MaintenanceID  uuid.UUID
	OrganizationID uuid.UUID
	DeviceID       uuid.UUID
	Name           string
	Type           string // totalDistance | odometer | hours
	StartValue     float64
	PeriodValue    float64
}

// MaintenanceStore retrieves maintenance rules linked to a device.
type MaintenanceStore interface {
	ListDeviceMaintenances(ctx context.Context, orgID, deviceID uuid.UUID) ([]MaintenanceAssignment, error)
}

// EvaluateMaintenance checks device_maintenances against current telemetry values
// and returns maintenance TransitionEvents when a period boundary is crossed.
func EvaluateMaintenance(ctx context.Context, store MaintenanceStore, prevAttrs, curAttrs map[string]any, orgID, deviceID uuid.UUID, posID int64, fixTime time.Time) []pipeline.TransitionEvent {
	if store == nil {
		return nil
	}
	items, err := store.ListDeviceMaintenances(ctx, orgID, deviceID)
	if err != nil || len(items) == 0 {
		return nil
	}

	var events []pipeline.TransitionEvent
	for _, m := range items {
		if m.PeriodValue <= 0 {
			continue
		}
		prevVal, okPrev := metricFloat(prevAttrs, m.Type)
		curVal, okCur := metricFloat(curAttrs, m.Type)
		if !okCur || curVal < m.StartValue {
			continue
		}
		if !okPrev {
			prevVal = m.StartValue
		}
		prevStep := math.Floor((prevVal - m.StartValue) / m.PeriodValue)
		curStep := math.Floor((curVal - m.StartValue) / m.PeriodValue)
		if curStep > prevStep {
			events = append(events, pipeline.TransitionEvent{
				OrganizationID: orgID,
				DeviceID:       deviceID,
				PositionID:     posID,
				Type:           "maintenance",
				EventTime:      fixTime.UTC(),
				Attributes: map[string]any{
					"maintenance_id":   m.MaintenanceID.String(),
					"maintenance_name": m.Name,
					"type":             m.Type,
					"value":            curVal,
				},
			})
		}
	}
	return events
}

func metricFloat(attrs map[string]any, key string) (float64, bool) {
	if attrs == nil {
		return 0, false
	}
	switch v := attrs[key].(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	default:
		return 0, false
	}
}
