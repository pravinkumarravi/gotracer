package apiv1

import (
	"bytes"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/reports"
	"app/policies"
	"app/repositories"
)

func parseReportRange(r *web.Request) (uuid.UUID, time.Time, time.Time, *web.Response) {
	p, _ := authhttp.PrincipalFrom(r)
	q := r.URL.Query()
	devID, err := uuid.Parse(q.Get("device_id"))
	if err != nil {
		return uuid.Nil, time.Time{}, time.Time{}, authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_device_id", "Valid device_id UUID is required.", nil)
	}
	if resp := checkDeviceAccess(r, p, devID); resp != nil {
		return uuid.Nil, time.Time{}, time.Time{}, resp
	}

	now := time.Now().UTC()
	from := now.Add(-24 * time.Hour)
	to := now
	if raw := q.Get("from"); raw != "" {
		if t, pErr := time.Parse(time.RFC3339, raw); pErr == nil {
			from = t.UTC()
		}
	}
	if raw := q.Get("to"); raw != "" {
		if t, pErr := time.Parse(time.RFC3339, raw); pErr == nil {
			to = t.UTC()
		}
	}
	if to.Before(from) || to.Sub(from) > 31*24*time.Hour {
		return uuid.Nil, time.Time{}, time.Time{}, authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_range", "Report time range must be positive and at most 31 days.", nil)
	}
	return devID, from, to, nil
}

func ReportsRoute(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devID, from, to, errResp := parseReportRange(r)
	if errResp != nil {
		return errResp
	}
	pts, err := repositories.LoadPositionsRange(r, db.From(r).Pool(), p.OrgID, devID, from, to, repositories.MaxReportPositions)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": pts, "from": from, "to": to})
}

func ReportsTrips(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devID, from, to, errResp := parseReportRange(r)
	if errResp != nil {
		return errResp
	}
	pts, err := repositories.LoadPositionsRange(r, db.From(r).Pool(), p.OrgID, devID, from, to, repositories.MaxReportPositions)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	trips, _ := reports.SegmentTripsAndStops(pts, reports.DefaultSegmentConfig())
	return web.JSON(map[string]any{"data": trips, "from": from, "to": to})
}

func ReportsStops(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devID, from, to, errResp := parseReportRange(r)
	if errResp != nil {
		return errResp
	}
	pts, err := repositories.LoadPositionsRange(r, db.From(r).Pool(), p.OrgID, devID, from, to, repositories.MaxReportPositions)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	_, stops := reports.SegmentTripsAndStops(pts, reports.DefaultSegmentConfig())
	return web.JSON(map[string]any{"data": stops, "from": from, "to": to})
}

func ReportsSummary(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devID, from, to, errResp := parseReportRange(r)
	if errResp != nil {
		return errResp
	}
	pool := db.From(r).Pool()
	pts, err := repositories.LoadPositionsRange(r, pool, p.OrgID, devID, from, to, repositories.MaxReportPositions)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	var (
		devName        string
		overspeedCount int64
		eventsCount    int64
	)
	_ = pool.QueryRowContext(r, `SELECT name FROM devices WHERE organization_id = $1 AND id = $2`, p.OrgID, devID).Scan(&devName)
	_ = pool.QueryRowContext(r, `SELECT COUNT(*) FROM events WHERE organization_id = $1 AND device_id = $2 AND event_time >= $3 AND event_time <= $4`, p.OrgID, devID, from, to).Scan(&eventsCount)
	_ = pool.QueryRowContext(r, `SELECT COUNT(*) FROM events WHERE organization_id = $1 AND device_id = $2 AND type = 'overspeed' AND event_time >= $3 AND event_time <= $4`, p.OrgID, devID, from, to).Scan(&overspeedCount)
	summary := reports.BuildSummary(devID, devName, pts, overspeedCount, eventsCount)
	return web.JSON(map[string]any{"data": []reports.Summary{summary}, "from": from, "to": to})
}

func ReportsEvents(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devID, _, _, errResp := parseReportRange(r)
	if errResp != nil {
		return errResp
	}
	items, next, err := repositories.NewEventRepo(db.From(r).Pool()).ListCursor(r, p, repositories.EventFilter{
		DeviceID: &devID,
		Limit:    200,
	})
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items, "next_cursor": next})
}

func ReportsRouteCSV(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devID, from, to, errResp := parseReportRange(r)
	if errResp != nil {
		return errResp
	}
	pts, err := repositories.LoadPositionsRange(r, db.From(r).Pool(), p.OrgID, devID, from, to, repositories.MaxReportPositions)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	var buf bytes.Buffer
	if err := reports.WriteRouteCSV(&buf, pts); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.Attachment("route-report.csv", bytes.NewReader(buf.Bytes())).WithHeader("Content-Type", "text/csv; charset=utf-8")
}

func ReportsTripsCSV(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devID, from, to, errResp := parseReportRange(r)
	if errResp != nil {
		return errResp
	}
	pts, err := repositories.LoadPositionsRange(r, db.From(r).Pool(), p.OrgID, devID, from, to, repositories.MaxReportPositions)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	trips, _ := reports.SegmentTripsAndStops(pts, reports.DefaultSegmentConfig())
	var buf bytes.Buffer
	if err := reports.WriteTripsCSV(&buf, trips); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.Attachment("trips-report.csv", bytes.NewReader(buf.Bytes())).WithHeader("Content-Type", "text/csv; charset=utf-8")
}

func ReportsSummaryXLSX(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	devID, from, to, errResp := parseReportRange(r)
	if errResp != nil {
		return errResp
	}
	pool := db.From(r).Pool()
	if !policies.Can(p, policies.PermReportsRead) {
		return authhttp.JSONError(r, http.StatusForbidden, "forbidden", "Permission denied.", nil)
	}
	pts, err := repositories.LoadPositionsRange(r, pool, p.OrgID, devID, from, to, repositories.MaxReportPositions)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	var (
		devName        string
		overspeedCount int64
		eventsCount    int64
	)
	_ = pool.QueryRowContext(r, `SELECT name FROM devices WHERE organization_id = $1 AND id = $2`, p.OrgID, devID).Scan(&devName)
	_ = pool.QueryRowContext(r, `SELECT COUNT(*) FROM events WHERE organization_id = $1 AND device_id = $2 AND event_time >= $3 AND event_time <= $4`, p.OrgID, devID, from, to).Scan(&eventsCount)
	_ = pool.QueryRowContext(r, `SELECT COUNT(*) FROM events WHERE organization_id = $1 AND device_id = $2 AND type = 'overspeed' AND event_time >= $3 AND event_time <= $4`, p.OrgID, devID, from, to).Scan(&overspeedCount)
	summary := reports.BuildSummary(devID, devName, pts, overspeedCount, eventsCount)

	var buf bytes.Buffer
	if err := reports.WriteSummaryXLSX(&buf, []reports.Summary{summary}); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.Attachment("summary-report.xlsx", bytes.NewReader(buf.Bytes())).
		WithHeader("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
}
