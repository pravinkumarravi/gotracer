package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"app/models"
	"app/policies"
)

// DashboardKPIs summarizes current fleet health and activity for the tenant.
type DashboardKPIs struct {
	TotalDevices       int     `json:"total_devices"`
	ActiveDevices      int     `json:"active_devices"`
	GroupCount         int     `json:"group_count"`
	OnlineCount        int     `json:"online_count"`
	OfflineCount       int     `json:"offline_count"`
	UnknownCount       int     `json:"unknown_count"`
	MovingCount        int     `json:"moving_count"`
	IdleCount          int     `json:"idle_count"`
	UnackedEventsCount int64   `json:"unacked_events_count"`
	DistanceTodayM     float64 `json:"distance_today_m"`
	GeofenceCount      int     `json:"geofence_count"`
	PendingCommands    int     `json:"pending_commands"`
	UnknownDeviceCount int     `json:"unknown_device_count"`
}

// DashboardEventBucket represents an hourly or daily event series bucket.
type DashboardEventBucket struct {
	BucketTime string `json:"bucket_time"`
	Label      string `json:"label"`
	Total      int    `json:"total"`
	Geofence   int    `json:"geofence"`
	Alerts     int    `json:"alerts"`
	Status     int    `json:"status"`
}

// DashboardDistanceBucket represents daily fleet distance in meters.
type DashboardDistanceBucket struct {
	BucketTime string  `json:"bucket_time"`
	Label      string  `json:"label"`
	DistanceM  float64 `json:"distance_m"`
}

// DashboardEventRow is a compact alert row enriched with device name.
type DashboardEventRow struct {
	ID             int64      `json:"id"`
	DeviceID       uuid.UUID  `json:"device_id"`
	DeviceName     string     `json:"device_name"`
	Type           string     `json:"type"`
	EventTime      time.Time  `json:"event_time"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
}

// DashboardMaintenanceRow summarizes upcoming or overdue device maintenance.
type DashboardMaintenanceRow struct {
	DeviceID        uuid.UUID `json:"device_id"`
	DeviceName      string    `json:"device_name"`
	MaintenanceID   uuid.UUID `json:"maintenance_id"`
	MaintenanceName string    `json:"maintenance_name"`
	Type            string    `json:"type"`
	CurrentValue    float64   `json:"current_value"`
	NextDueValue    float64   `json:"next_due_value"`
	Remaining       float64   `json:"remaining"`
	Status          string    `json:"status"` // overdue | due_soon | ok
}

// DashboardCommandRow is a compact outbound command row.
type DashboardCommandRow struct {
	ID         uuid.UUID  `json:"id"`
	DeviceID   uuid.UUID  `json:"device_id"`
	DeviceName string     `json:"device_name"`
	Type       string     `json:"type"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	SentAt     *time.Time `json:"sent_at"`
	AckedAt    *time.Time `json:"acked_at"`
}

// DashboardUnknownDeviceRow represents an unregistered tracker sighting (admin/owner only).
type DashboardUnknownDeviceRow struct {
	UniqueID    string    `json:"unique_id"`
	Protocol    string    `json:"protocol"`
	LastIP      string    `json:"last_ip"`
	PacketCount int64     `json:"packet_count"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

// DashboardPayload holds all initial Inertia props for Dashboard/Index.
type DashboardPayload struct {
	KPIs            DashboardKPIs                     `json:"kpis"`
	Events24h       []DashboardEventBucket            `json:"events_24h"`
	Events7d        []DashboardEventBucket            `json:"events_7d"`
	Distance7d      []DashboardDistanceBucket         `json:"distance_7d"`
	UnackedEvents   []DashboardEventRow               `json:"unacked_events"`
	Devices         []models.DeviceWithLatestPosition `json:"devices"`
	DriverNames     map[string]string                 `json:"driver_names"`
	Geofences       []models.Geofence                 `json:"geofences"`
	MaintenancesDue []DashboardMaintenanceRow         `json:"maintenances_due"`
	RecentCommands  []DashboardCommandRow             `json:"recent_commands"`
	UnknownDevices  []DashboardUnknownDeviceRow       `json:"unknown_devices"`
	CanSeeUnknown   bool                              `json:"can_see_unknown"`
	ServerTime      string                            `json:"server_time"`
}

// DashboardRepo aggregates org- and RBAC-scoped dashboard metrics.
type DashboardRepo struct {
	db Executor
}

func NewDashboardRepo(db Executor) *DashboardRepo {
	return &DashboardRepo{db: db}
}

func (r *DashboardRepo) Load(ctx context.Context, p policies.Principal) (DashboardPayload, error) {
	now := time.Now().UTC()
	out := DashboardPayload{
		Events24h:       []DashboardEventBucket{},
		Events7d:        []DashboardEventBucket{},
		Distance7d:      []DashboardDistanceBucket{},
		UnackedEvents:   []DashboardEventRow{},
		Devices:         []models.DeviceWithLatestPosition{},
		DriverNames:     map[string]string{},
		Geofences:       []models.Geofence{},
		MaintenancesDue: []DashboardMaintenanceRow{},
		RecentCommands:  []DashboardCommandRow{},
		UnknownDevices:  []DashboardUnknownDeviceRow{},
		CanSeeUnknown:   policies.HasOrgWideFleetAccess(p),
		ServerTime:      now.Format(time.RFC3339),
	}

	if policies.Can(p, policies.PermDevicesRead) {
		devs, _, err := NewDeviceRepo(r.db).ListVisible(ctx, p, DeviceFilter{Limit: 500})
		if err != nil {
			return out, fmt.Errorf("dashboard load devices: %w", err)
		}
		if devs != nil {
			out.Devices = devs
		}
	}

	deviceIDSet := make(map[uuid.UUID]bool, len(out.Devices))
	deviceIDs := make([]uuid.UUID, 0, len(out.Devices))
	for _, d := range out.Devices {
		out.KPIs.TotalDevices++
		deviceIDSet[d.ID] = true
		deviceIDs = append(deviceIDs, d.ID)
		if d.DisabledAt != nil {
			continue
		}
		out.KPIs.ActiveDevices++
		switch d.Status {
		case models.DeviceStatusOnline:
			out.KPIs.OnlineCount++
		case models.DeviceStatusOffline:
			out.KPIs.OfflineCount++
		default:
			out.KPIs.UnknownCount++
		}
		if d.Status == models.DeviceStatusOnline && d.LatestPosition != nil {
			if d.LatestPosition.SpeedKPH > 0.5 {
				out.KPIs.MovingCount++
			} else if isIgnitionTrue(d.LatestPosition.Attributes) {
				out.KPIs.IdleCount++
			}
		}
	}

	_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM groups WHERE organization_id = $1`, p.OrgID).Scan(&out.KPIs.GroupCount)

	if policies.Can(p, policies.PermGeofencesRead) {
		if gfs, err := NewGeofenceRepo(r.db).ListByOrg(ctx, p.OrgID); err == nil && gfs != nil {
			out.Geofences = gfs
			out.KPIs.GeofenceCount = len(gfs)
		}
	}

	if policies.Can(p, policies.PermDriversRead) {
		if drivers, err := NewDriverRepo(r.db).ListByOrg(ctx, p.OrgID); err == nil {
			for _, drv := range drivers {
				out.DriverNames[drv.ID.String()] = drv.Name
			}
		}
	}

	// Unacknowledged alert count + recent rows
	if policies.Can(p, policies.PermEventsRead) {
		if policies.HasOrgWideFleetAccess(p) {
			_ = r.db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM events WHERE organization_id = $1 AND acknowledged_at IS NULL
			`, p.OrgID).Scan(&out.KPIs.UnackedEventsCount)
			out.UnackedEvents = r.loadUnackedEvents(ctx, p.OrgID, nil)
			out.Events24h = r.loadEvents24h(ctx, p.OrgID, nil, now)
			out.Events7d = r.loadEvents7d(ctx, p.OrgID, nil, now)
		} else if len(deviceIDs) > 0 {
			_ = r.db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM events
				WHERE organization_id = $1 AND acknowledged_at IS NULL AND device_id = ANY($2)
			`, p.OrgID, deviceIDs).Scan(&out.KPIs.UnackedEventsCount)
			out.UnackedEvents = r.loadUnackedEvents(ctx, p.OrgID, deviceIDs)
			out.Events24h = r.loadEvents24h(ctx, p.OrgID, deviceIDs, now)
			out.Events7d = r.loadEvents7d(ctx, p.OrgID, deviceIDs, now)
		}
	}

	// Distance today + 7-day trend
	if policies.Can(p, policies.PermPositionsRead) {
		if policies.HasOrgWideFleetAccess(p) {
			out.Distance7d, out.KPIs.DistanceTodayM = r.loadDistance7d(ctx, p.OrgID, nil, now)
		} else if len(deviceIDs) > 0 {
			out.Distance7d, out.KPIs.DistanceTodayM = r.loadDistance7d(ctx, p.OrgID, deviceIDs, now)
		}
	}

	// Maintenance due / upcoming
	if policies.Can(p, policies.PermMaintenancesRead) && len(out.Devices) > 0 {
		out.MaintenancesDue = r.loadMaintenancesDue(ctx, p.OrgID, out.Devices, deviceIDSet)
	}

	// Recent outbound commands
	if policies.Can(p, policies.PermCommandsRead) {
		if policies.HasOrgWideFleetAccess(p) {
			_ = r.db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM commands WHERE organization_id = $1 AND status IN ('pending', 'queued')
			`, p.OrgID).Scan(&out.KPIs.PendingCommands)
			out.RecentCommands = r.loadRecentCommands(ctx, p.OrgID, nil)
		} else if len(deviceIDs) > 0 {
			_ = r.db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM commands
				WHERE organization_id = $1 AND status IN ('pending', 'queued') AND device_id = ANY($2)
			`, p.OrgID, deviceIDs).Scan(&out.KPIs.PendingCommands)
			out.RecentCommands = r.loadRecentCommands(ctx, p.OrgID, deviceIDs)
		}
	}

	// Unknown devices (global table — owner/admin only)
	if out.CanSeeUnknown {
		_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM unknown_devices`).Scan(&out.KPIs.UnknownDeviceCount)
		out.UnknownDevices = r.loadUnknownDevices(ctx)
	}

	return out, nil
}

func isIgnitionTrue(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var attrs map[string]any
	if err := json.Unmarshal(raw, &attrs); err != nil {
		return false
	}
	v, ok := attrs["ignition"]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	return ok && b
}

func jsonNumberAttr(raw json.RawMessage, key string) float64 {
	if len(raw) == 0 {
		return 0
	}
	var attrs map[string]any
	if err := json.Unmarshal(raw, &attrs); err != nil {
		return 0
	}
	if v, ok := attrs[key].(float64); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v
	}
	return 0
}

func (r *DashboardRepo) loadUnackedEvents(ctx context.Context, orgID uuid.UUID, deviceIDs []uuid.UUID) []DashboardEventRow {
	var (
		rows *sql.Rows
		err  error
	)
	if deviceIDs == nil {
		rows, err = r.db.QueryContext(ctx, `
			SELECT e.id, e.device_id, d.name, e.type, e.event_time, e.acknowledged_at
			FROM events e
			JOIN devices d ON d.id = e.device_id AND d.organization_id = e.organization_id
			WHERE e.organization_id = $1 AND e.acknowledged_at IS NULL
			ORDER BY e.event_time DESC, e.id DESC
			LIMIT 8
		`, orgID)
	} else {
		rows, err = r.db.QueryContext(ctx, `
			SELECT e.id, e.device_id, d.name, e.type, e.event_time, e.acknowledged_at
			FROM events e
			JOIN devices d ON d.id = e.device_id AND d.organization_id = e.organization_id
			WHERE e.organization_id = $1 AND e.acknowledged_at IS NULL AND e.device_id = ANY($2)
			ORDER BY e.event_time DESC, e.id DESC
			LIMIT 8
		`, orgID, deviceIDs)
	}
	if err != nil {
		return []DashboardEventRow{}
	}
	defer rows.Close()

	out := []DashboardEventRow{}
	for rows.Next() {
		var item DashboardEventRow
		var ack sql.NullTime
		if scanErr := rows.Scan(&item.ID, &item.DeviceID, &item.DeviceName, &item.Type, &item.EventTime, &ack); scanErr == nil {
			if ack.Valid {
				t := ack.Time.UTC()
				item.AcknowledgedAt = &t
			}
			item.EventTime = item.EventTime.UTC()
			out = append(out, item)
		}
	}
	return out
}

func (r *DashboardRepo) loadEvents24h(ctx context.Context, orgID uuid.UUID, deviceIDs []uuid.UUID, now time.Time) []DashboardEventBucket {
	end := now.Truncate(time.Hour)
	start := end.Add(-23 * time.Hour)
	return r.loadEventBuckets(ctx, orgID, deviceIDs, start, end, "1 hour", "hour", "15:04")
}

func (r *DashboardRepo) loadEvents7d(ctx context.Context, orgID uuid.UUID, deviceIDs []uuid.UUID, now time.Time) []DashboardEventBucket {
	y, m, d := now.Date()
	end := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	start := end.AddDate(0, 0, -6)
	return r.loadEventBuckets(ctx, orgID, deviceIDs, start, end, "1 day", "day", "Jan 02")
}

func (r *DashboardRepo) loadEventBuckets(
	ctx context.Context,
	orgID uuid.UUID,
	deviceIDs []uuid.UUID,
	start, end time.Time,
	interval, truncUnit, labelLayout string,
) []DashboardEventBucket {
	var (
		rows *sql.Rows
		err  error
	)
	if deviceIDs == nil {
		rows, err = r.db.QueryContext(ctx, `
			WITH buckets AS (
				SELECT generate_series($2::timestamptz, $3::timestamptz, $4::interval) AS bt
			),
			counts AS (
				SELECT
					date_trunc($5, event_time AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS bt,
					COUNT(*) AS total,
					COUNT(*) FILTER (WHERE type LIKE 'geofence%') AS geofence,
					COUNT(*) FILTER (WHERE type IN ('deviceOverspeed', 'alarm', 'maintenance', 'deviceOffline')) AS alerts,
					COUNT(*) FILTER (WHERE type NOT LIKE 'geofence%' AND type NOT IN ('deviceOverspeed', 'alarm', 'maintenance', 'deviceOffline')) AS status
				FROM events
				WHERE organization_id = $1 AND event_time >= $2 AND event_time < ($3::timestamptz + $4::interval)
				GROUP BY 1
			)
			SELECT b.bt, COALESCE(c.total, 0), COALESCE(c.geofence, 0), COALESCE(c.alerts, 0), COALESCE(c.status, 0)
			FROM buckets b
			LEFT JOIN counts c ON c.bt = b.bt
			ORDER BY b.bt ASC
		`, orgID, start, end, interval, truncUnit)
	} else {
		rows, err = r.db.QueryContext(ctx, `
			WITH buckets AS (
				SELECT generate_series($2::timestamptz, $3::timestamptz, $4::interval) AS bt
			),
			counts AS (
				SELECT
					date_trunc($5, event_time AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS bt,
					COUNT(*) AS total,
					COUNT(*) FILTER (WHERE type LIKE 'geofence%') AS geofence,
					COUNT(*) FILTER (WHERE type IN ('deviceOverspeed', 'alarm', 'maintenance', 'deviceOffline')) AS alerts,
					COUNT(*) FILTER (WHERE type NOT LIKE 'geofence%' AND type NOT IN ('deviceOverspeed', 'alarm', 'maintenance', 'deviceOffline')) AS status
				FROM events
				WHERE organization_id = $1 AND device_id = ANY($6)
				  AND event_time >= $2 AND event_time < ($3::timestamptz + $4::interval)
				GROUP BY 1
			)
			SELECT b.bt, COALESCE(c.total, 0), COALESCE(c.geofence, 0), COALESCE(c.alerts, 0), COALESCE(c.status, 0)
			FROM buckets b
			LEFT JOIN counts c ON c.bt = b.bt
			ORDER BY b.bt ASC
		`, orgID, start, end, interval, truncUnit, deviceIDs)
	}
	if err != nil {
		return []DashboardEventBucket{}
	}
	defer rows.Close()

	out := []DashboardEventBucket{}
	for rows.Next() {
		var bt time.Time
		var item DashboardEventBucket
		if scanErr := rows.Scan(&bt, &item.Total, &item.Geofence, &item.Alerts, &item.Status); scanErr == nil {
			bt = bt.UTC()
			item.BucketTime = bt.Format(time.RFC3339)
			item.Label = bt.Format(labelLayout)
			out = append(out, item)
		}
	}
	return out
}

func (r *DashboardRepo) loadDistance7d(ctx context.Context, orgID uuid.UUID, deviceIDs []uuid.UUID, now time.Time) ([]DashboardDistanceBucket, float64) {
	y, m, d := now.Date()
	end := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	start := end.AddDate(0, 0, -6)

	var (
		rows *sql.Rows
		err  error
	)
	if deviceIDs == nil {
		rows, err = r.db.QueryContext(ctx, `
			WITH buckets AS (
				SELECT generate_series($2::timestamptz, $3::timestamptz, INTERVAL '1 day') AS bt
			),
			dist AS (
				SELECT
					date_trunc('day', fix_time AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS bt,
					SUM(
						CASE
							WHEN (attributes->>'distance') ~ '^[0-9]+(\.[0-9]+)?$'
							THEN (attributes->>'distance')::double precision
							ELSE 0
						END
					) AS distance_m
				FROM positions
				WHERE organization_id = $1 AND fix_time >= $2 AND fix_time < ($3::timestamptz + INTERVAL '1 day')
				GROUP BY 1
			)
			SELECT b.bt, COALESCE(d.distance_m, 0)
			FROM buckets b
			LEFT JOIN dist d ON d.bt = b.bt
			ORDER BY b.bt ASC
		`, orgID, start, end)
	} else {
		rows, err = r.db.QueryContext(ctx, `
			WITH buckets AS (
				SELECT generate_series($2::timestamptz, $3::timestamptz, INTERVAL '1 day') AS bt
			),
			dist AS (
				SELECT
					date_trunc('day', fix_time AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS bt,
					SUM(
						CASE
							WHEN (attributes->>'distance') ~ '^[0-9]+(\.[0-9]+)?$'
							THEN (attributes->>'distance')::double precision
							ELSE 0
						END
					) AS distance_m
				FROM positions
				WHERE organization_id = $1 AND device_id = ANY($4)
				  AND fix_time >= $2 AND fix_time < ($3::timestamptz + INTERVAL '1 day')
				GROUP BY 1
			)
			SELECT b.bt, COALESCE(d.distance_m, 0)
			FROM buckets b
			LEFT JOIN dist d ON d.bt = b.bt
			ORDER BY b.bt ASC
		`, orgID, start, end, deviceIDs)
	}
	if err != nil {
		return []DashboardDistanceBucket{}, 0
	}
	defer rows.Close()

	out := []DashboardDistanceBucket{}
	todayDist := 0.0
	for rows.Next() {
		var bt time.Time
		var item DashboardDistanceBucket
		if scanErr := rows.Scan(&bt, &item.DistanceM); scanErr == nil {
			bt = bt.UTC()
			item.BucketTime = bt.Format(time.RFC3339)
			item.Label = bt.Format("Jan 02")
			if bt.Equal(end) {
				todayDist = item.DistanceM
			}
			out = append(out, item)
		}
	}
	return out, todayDist
}

func (r *DashboardRepo) loadMaintenancesDue(
	ctx context.Context,
	orgID uuid.UUID,
	devices []models.DeviceWithLatestPosition,
	allowed map[uuid.UUID]bool,
) []DashboardMaintenanceRow {
	devByID := make(map[uuid.UUID]models.DeviceWithLatestPosition, len(devices))
	for _, d := range devices {
		devByID[d.ID] = d
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT dm.device_id, m.id, m.name, m.type, m.start_value, m.period_value
		FROM device_maintenances dm
		JOIN maintenances m ON m.id = dm.maintenance_id AND m.organization_id = dm.organization_id
		WHERE dm.organization_id = $1
		ORDER BY m.name ASC
		LIMIT 50
	`, orgID)
	if err != nil {
		return []DashboardMaintenanceRow{}
	}
	defer rows.Close()

	out := []DashboardMaintenanceRow{}
	for rows.Next() {
		var devID, maintID uuid.UUID
		var name, mType string
		var startVal, periodVal float64
		if scanErr := rows.Scan(&devID, &maintID, &name, &mType, &startVal, &periodVal); scanErr != nil {
			continue
		}
		if !allowed[devID] {
			continue
		}
		dev := devByID[devID]
		current := 0.0
		if dev.LatestPosition != nil {
			current = jsonNumberAttr(dev.LatestPosition.Attributes, mType)
		}
		nextDue := startVal + periodVal
		if periodVal > 0 && current >= startVal {
			steps := math.Floor((current-startVal)/periodVal) + 1
			nextDue = startVal + steps*periodVal
		}
		remaining := nextDue - current
		status := "ok"
		if current >= startVal && periodVal > 0 && remaining <= periodVal*0.15 {
			status = "due_soon"
		}
		if current >= nextDue || (current > startVal && math.Abs(remaining) < 1e-6) {
			status = "overdue"
		}
		out = append(out, DashboardMaintenanceRow{
			DeviceID:        devID,
			DeviceName:      dev.Name,
			MaintenanceID:   maintID,
			MaintenanceName: name,
			Type:            mType,
			CurrentValue:    current,
			NextDueValue:    nextDue,
			Remaining:       remaining,
			Status:          status,
		})
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func (r *DashboardRepo) loadRecentCommands(ctx context.Context, orgID uuid.UUID, deviceIDs []uuid.UUID) []DashboardCommandRow {
	var (
		rows *sql.Rows
		err  error
	)
	if deviceIDs == nil {
		rows, err = r.db.QueryContext(ctx, `
			SELECT c.id, c.device_id, d.name, c.type, c.status, c.created_at, c.sent_at, c.acked_at
			FROM commands c
			JOIN devices d ON d.id = c.device_id AND d.organization_id = c.organization_id
			WHERE c.organization_id = $1
			ORDER BY c.created_at DESC
			LIMIT 8
		`, orgID)
	} else {
		rows, err = r.db.QueryContext(ctx, `
			SELECT c.id, c.device_id, d.name, c.type, c.status, c.created_at, c.sent_at, c.acked_at
			FROM commands c
			JOIN devices d ON d.id = c.device_id AND d.organization_id = c.organization_id
			WHERE c.organization_id = $1 AND c.device_id = ANY($2)
			ORDER BY c.created_at DESC
			LIMIT 8
		`, orgID, deviceIDs)
	}
	if err != nil {
		return []DashboardCommandRow{}
	}
	defer rows.Close()

	out := []DashboardCommandRow{}
	for rows.Next() {
		var item DashboardCommandRow
		var sentAt, ackedAt sql.NullTime
		if scanErr := rows.Scan(&item.ID, &item.DeviceID, &item.DeviceName, &item.Type, &item.Status, &item.CreatedAt, &sentAt, &ackedAt); scanErr == nil {
			item.CreatedAt = item.CreatedAt.UTC()
			if sentAt.Valid {
				t := sentAt.Time.UTC()
				item.SentAt = &t
			}
			if ackedAt.Valid {
				t := ackedAt.Time.UTC()
				item.AckedAt = &t
			}
			out = append(out, item)
		}
	}
	return out
}

func (r *DashboardRepo) loadUnknownDevices(ctx context.Context) []DashboardUnknownDeviceRow {
	rows, err := r.db.QueryContext(ctx, `
		SELECT unique_id, protocol, COALESCE(host(last_ip), ''), packet_count, last_seen_at
		FROM unknown_devices
		ORDER BY last_seen_at DESC
		LIMIT 8
	`)
	if err != nil {
		return []DashboardUnknownDeviceRow{}
	}
	defer rows.Close()

	out := []DashboardUnknownDeviceRow{}
	for rows.Next() {
		var item DashboardUnknownDeviceRow
		if scanErr := rows.Scan(&item.UniqueID, &item.Protocol, &item.LastIP, &item.PacketCount, &item.LastSeenAt); scanErr == nil {
			item.LastIP = strings.TrimSpace(item.LastIP)
			item.LastSeenAt = item.LastSeenAt.UTC()
			out = append(out, item)
		}
	}
	return out
}
