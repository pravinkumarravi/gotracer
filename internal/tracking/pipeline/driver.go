package pipeline

import (
	"context"

	"github.com/google/uuid"
)

// DriverResolver maps an organization-scoped driverUniqueId token to drivers.id.
type DriverResolver interface {
	ResolveDriverID(ctx context.Context, orgID uuid.UUID, uniqueID string) (*uuid.UUID, error)
}

// ResolveDriver resolves driverUniqueId against org-scoped drivers and emits driverChanged.
func ResolveDriver(ctx context.Context, resolver DriverResolver, pos *EnrichedPosition, state *DeviceState) *TransitionEvent {
	if resolver == nil || pos.OutOfOrder {
		return nil
	}
	raw, ok := pos.Attributes["driverUniqueId"].(string)
	if !ok || raw == "" || raw == state.LastDriverUID {
		return nil
	}
	driverID, err := resolver.ResolveDriverID(ctx, pos.OrganizationID, raw)
	if err != nil || driverID == nil {
		return nil
	}

	prev := state.CurrentDriverID
	changed := prev == nil || *prev != *driverID
	state.CurrentDriverID = driverID
	state.LastDriverUID = raw
	pos.CurrentDriverID = driverID
	pos.DriverChanged = changed

	if !changed {
		return nil
	}
	return &TransitionEvent{
		OrganizationID: pos.OrganizationID,
		DeviceID:       pos.DeviceID,
		Type:           "driverChanged",
		EventTime:      pos.FixTime,
		Attributes:     map[string]any{"driver_id": driverID.String(), "driver_unique_id": raw},
	}
}
