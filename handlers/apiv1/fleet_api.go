package apiv1

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/redis"
	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/geo"
	"app/internal/tracking/session"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/services"
)

const maxPositionRange = 31 * 24 * time.Hour

func isCheckViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "23514")
}

func checkDeviceAccess(r *web.Request, p policies.Principal, id uuid.UUID) *web.Response {
	devRepo := repositories.NewDeviceRepo(db.From(r).Pool())
	orgID, err := devRepo.FindOrgID(r, id)
	if errors.Is(err, repositories.ErrNotFound) || orgID != p.OrgID {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Device not found.", nil)
	}
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	allowed, err := devRepo.CanUserAccess(r, p, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if !allowed {
		return authhttp.JSONError(r, http.StatusForbidden, "forbidden", "You do not have access to this device.", nil)
	}
	return nil
}

func ListDevices(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	var filter repositories.DeviceFilter
	filter.Query = q.Get("q")
	filter.Status = q.Get("status")
	filter.Category = q.Get("category")
	filter.Limit = limit
	filter.Offset = offset
	if raw := strings.TrimSpace(q.Get("group_id")); raw != "" {
		if gid, err := uuid.Parse(raw); err == nil {
			filter.GroupID = &gid
		}
	}
	if raw := strings.TrimSpace(q.Get("disabled")); raw != "" {
		if b, err := strconv.ParseBool(raw); err == nil {
			filter.Disabled = &b
		}
	}

	items, total, err := repositories.NewDeviceRepo(db.From(r).Pool()).ListVisible(r, p, filter)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items, "total": total})
}

type deviceInput struct {
	Name           string     `json:"name"`
	UniqueID       string     `json:"unique_id"`
	GroupID        *string    `json:"group_id"`
	CalendarID     *string    `json:"calendar_id"`
	Category       string     `json:"category"`
	Model          string     `json:"model"`
	Phone          string     `json:"phone"`
	Contact        string     `json:"contact"`
	ExpirationTime *time.Time `json:"expiration_time"`
	Disabled       *bool      `json:"disabled"`
}

func StoreDevice(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[deviceInput]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}
	if strings.TrimSpace(in.Name) == "" {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Device name is required.", map[string][]string{"name": {"Device name is required."}})
	}
	uid, err := geo.ValidateUniqueID(in.UniqueID)
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_unique_id", err.Error(), map[string][]string{"unique_id": {err.Error()}})
	}

	pool := db.From(r).Pool()
	var groupID *uuid.UUID
	if in.GroupID != nil && strings.TrimSpace(*in.GroupID) != "" {
		gid, parseErr := uuid.Parse(strings.TrimSpace(*in.GroupID))
		if parseErr != nil {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid group_id.", nil)
		}
		if _, findErr := repositories.NewGroupRepo(pool).FindByID(r, p.OrgID, gid); findErr != nil {
			return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Group not found.", nil)
		}
		groupID = &gid
	}

	d := &models.Device{
		OrganizationID: p.OrgID,
		GroupID:        groupID,
		Name:           strings.TrimSpace(in.Name),
		UniqueID:       uid,
		Category:       strings.TrimSpace(in.Category),
		Model:          strings.TrimSpace(in.Model),
		Phone:          strings.TrimSpace(in.Phone),
		Contact:        strings.TrimSpace(in.Contact),
		ExpirationTime: in.ExpirationTime,
	}
	if err := repositories.NewDeviceRepo(pool).Create(r, d); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.JSONError(r, http.StatusConflict, "unique_id_taken", "A device with this unique_id is already registered.", nil)
		}
		if isCheckViolation(err) {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid device category or status.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "device.created", "device", d.ID.String(), authhttp.AuditMeta(r), map[string]any{"unique_id": d.UniqueID})
	session.PublishDeviceInvalidation(r, redis.From(r), d.UniqueID)
	return web.Created(d)
}

func ShowDevice(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Device not found.", nil)
	}
	if denied := checkDeviceAccess(r, p, id); denied != nil {
		return denied
	}
	d, err := repositories.NewDeviceRepo(db.From(r).Pool()).FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(d)
}

func UpdateDevice(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Device not found.", nil)
	}
	if denied := checkDeviceAccess(r, p, id); denied != nil {
		return denied
	}
	in, err := r.Bind[deviceInput]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}
	pool := db.From(r).Pool()
	devRepo := repositories.NewDeviceRepo(pool)
	cur, err := devRepo.FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}

	d := cur.Device
	if strings.TrimSpace(in.Name) != "" {
		d.Name = strings.TrimSpace(in.Name)
	}
	if in.GroupID != nil {
		if strings.TrimSpace(*in.GroupID) == "" {
			d.GroupID = nil
		} else {
			gid, parseErr := uuid.Parse(strings.TrimSpace(*in.GroupID))
			if parseErr != nil {
				return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid group_id.", nil)
			}
			if _, findErr := repositories.NewGroupRepo(pool).FindByID(r, p.OrgID, gid); findErr != nil {
				return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Group not found.", nil)
			}
			d.GroupID = &gid
		}
	}
	if strings.TrimSpace(in.Category) != "" {
		d.Category = strings.TrimSpace(in.Category)
	}
	if in.Model != "" {
		d.Model = strings.TrimSpace(in.Model)
	}
	if in.Phone != "" {
		d.Phone = strings.TrimSpace(in.Phone)
	}
	if in.Contact != "" {
		d.Contact = strings.TrimSpace(in.Contact)
	}
	if in.ExpirationTime != nil {
		d.ExpirationTime = in.ExpirationTime
	}
	if in.Disabled != nil {
		if *in.Disabled {
			now := time.Now().UTC()
			d.DisabledAt = &now
		} else {
			d.DisabledAt = nil
		}
	}
	if err := devRepo.Update(r, &d); err != nil {
		if isCheckViolation(err) {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid device category.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "device.updated", "device", d.ID.String(), authhttp.AuditMeta(r), nil)
	session.PublishDeviceInvalidation(r, redis.From(r), cur.UniqueID, d.UniqueID)
	return web.JSON(d)
}

func DeleteDevice(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Device not found.", nil)
	}
	if denied := checkDeviceAccess(r, p, id); denied != nil {
		return denied
	}
	pool := db.From(r).Pool()
	cur, err := repositories.NewDeviceRepo(pool).FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if err := repositories.NewDeviceRepo(pool).Delete(r, p.OrgID, id); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "device.deleted", "device", id.String(), authhttp.AuditMeta(r), nil)
	session.PublishDeviceInvalidation(r, redis.From(r), cur.UniqueID)
	return web.NoContent()
}

func replaceDeviceLink(r *web.Request, table, fkCol, refTable, auditAction string, extract func(map[string][]string) []string) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Device not found.", nil)
	}
	if denied := checkDeviceAccess(r, p, id); denied != nil {
		return denied
	}
	payload, err := r.Bind[map[string][]string]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}
	rawIDs := extract(payload)
	ids := make([]uuid.UUID, 0, len(rawIDs))
	for _, s := range rawIDs {
		parsed, parseErr := uuid.Parse(strings.TrimSpace(s))
		if parseErr != nil {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid UUID in link list.", nil)
		}
		ids = append(ids, parsed)
	}
	pool := db.From(r).Pool()
	if err := repositories.NewDeviceRepo(pool).ReplaceLinks(r, table, fkCol, p.OrgID, id, refTable, ids); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, auditAction, "device", id.String(), authhttp.AuditMeta(r), map[string]any{"count": len(ids)})
	return web.NoContent()
}

func ReplaceDeviceAssignments(r *web.Request) *web.Response {
	return replaceDeviceLink(r, "device_assignments", "user_id", "users", "device.assignments_updated", func(m map[string][]string) []string { return m["user_ids"] })
}
func ReplaceDeviceGeofences(r *web.Request) *web.Response {
	return replaceDeviceLink(r, "device_geofences", "geofence_id", "geofences", "device.geofences_updated", func(m map[string][]string) []string { return m["geofence_ids"] })
}
func ReplaceDeviceDrivers(r *web.Request) *web.Response {
	return replaceDeviceLink(r, "device_drivers", "driver_id", "drivers", "device.drivers_updated", func(m map[string][]string) []string { return m["driver_ids"] })
}
func ReplaceDeviceMaintenances(r *web.Request) *web.Response {
	return replaceDeviceLink(r, "device_maintenances", "maintenance_id", "maintenances", "device.maintenances_updated", func(m map[string][]string) []string { return m["maintenance_ids"] })
}

func ListDevicePositions(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Device not found.", nil)
	}
	if denied := checkDeviceAccess(r, p, id); denied != nil {
		return denied
	}
	q := r.URL.Query()
	from, err := time.Parse(time.RFC3339, q.Get("from"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_time_range", "Query param 'from' must be RFC3339 UTC timestamp.", nil)
	}
	to, err := time.Parse(time.RFC3339, q.Get("to"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_time_range", "Query param 'to' must be RFC3339 UTC timestamp.", nil)
	}
	if from.After(to) {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_time_range", "'from' must be before or equal to 'to'.", nil)
	}
	if to.Sub(from) > maxPositionRange {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "range_too_large", "Time range must not exceed 31 days.", nil)
	}

	cur, err := repositories.DecodeCursor(q.Get("cursor"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid pagination cursor.", nil)
	}
	var validOnly *bool
	if raw := strings.TrimSpace(q.Get("valid")); raw != "" {
		if b, parseErr := strconv.ParseBool(raw); parseErr == nil {
			validOnly = &b
		}
	}
	limit, _ := strconv.Atoi(q.Get("limit"))

	items, next, err := repositories.NewPositionRepo(db.From(r).Pool()).ListByDeviceCursor(r, p.OrgID, id, from, to, validOnly, cur, limit)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items, "next_cursor": next})
}

func ListGeofences(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewGeofenceRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items})
}

type geofenceInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	AreaType    string          `json:"area_type"`
	Geometry    json.RawMessage `json:"geometry"`
	RadiusM     *float64        `json:"radius_m"`
}

func StoreGeofence(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	var in geofenceInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Name) == "" {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Valid geofence name and geometry are required.", nil)
	}
	valid, err := geo.ParseAndValidateGeofence(in.AreaType, in.Geometry, in.RadiusM)
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_geofence", err.Error(), map[string][]string{"geometry": {err.Error()}})
	}
	g := &models.Geofence{
		OrganizationID: p.OrgID,
		Name:           strings.TrimSpace(in.Name),
		Description:    strings.TrimSpace(in.Description),
		AreaType:       string(valid.AreaType),
		Geometry:       json.RawMessage(valid.CanonicalJSON),
		RadiusM:        valid.RadiusM,
	}
	pool := db.From(r).Pool()
	if err := repositories.NewGeofenceRepo(pool).Create(r, g); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.JSONError(r, http.StatusConflict, "name_taken", "A geofence with this name already exists.", nil)
		}
		if isCheckViolation(err) {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_geofence", "Geofence geometry failed spatial validity checks.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "geofence.created", "geofence", g.ID.String(), authhttp.AuditMeta(r), nil)
	return web.Created(g)
}

func ShowGeofence(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Geofence not found.", nil)
	}
	g, err := repositories.NewGeofenceRepo(db.From(r).Pool()).FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(g)
}

func UpdateGeofence(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Geofence not found.", nil)
	}
	in, err := r.Bind[geofenceInput]()
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid JSON payload.", nil)
	}
	pool := db.From(r).Pool()
	repo := repositories.NewGeofenceRepo(pool)
	cur, err := repo.FindByID(r, p.OrgID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	areaType := in.AreaType
	if areaType == "" {
		areaType = cur.AreaType
	}
	geom := in.Geometry
	if len(geom) == 0 {
		geom = cur.Geometry
	}
	valid, err := geo.ParseAndValidateGeofence(areaType, geom, in.RadiusM)
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_geofence", err.Error(), nil)
	}
	if strings.TrimSpace(in.Name) != "" {
		cur.Name = strings.TrimSpace(in.Name)
	}
	cur.Description = strings.TrimSpace(in.Description)
	cur.AreaType = string(valid.AreaType)
	cur.Geometry = json.RawMessage(valid.CanonicalJSON)
	cur.RadiusM = valid.RadiusM
	if err := repo.Update(r, cur); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.JSONError(r, http.StatusConflict, "name_taken", "A geofence with this name already exists.", nil)
		}
		if isCheckViolation(err) {
			return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_geofence", "Geofence geometry failed spatial validity checks.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "geofence.updated", "geofence", cur.ID.String(), authhttp.AuditMeta(r), nil)
	return web.JSON(cur)
}

func DeleteGeofence(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Geofence not found.", nil)
	}
	pool := db.From(r).Pool()
	if err := repositories.NewGeofenceRepo(pool).Delete(r, p.OrgID, id); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "geofence.deleted", "geofence", id.String(), authhttp.AuditMeta(r), nil)
	return web.NoContent()
}

func ListDrivers(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewDriverRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items})
}

type driverInput struct {
	Name          string `json:"name"`
	UniqueID      string `json:"unique_id"`
	Phone         string `json:"phone"`
	LicenseNumber string `json:"license_number"`
}

func StoreDriver(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[driverInput]()
	if err != nil || strings.TrimSpace(in.Name) == "" {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Driver name and unique_id are required.", nil)
	}
	uid, err := geo.ValidateUniqueID(in.UniqueID)
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_unique_id", err.Error(), nil)
	}
	d := &models.Driver{
		OrganizationID: p.OrgID,
		Name:           strings.TrimSpace(in.Name),
		UniqueID:       uid,
		Phone:          strings.TrimSpace(in.Phone),
		LicenseNumber:  strings.TrimSpace(in.LicenseNumber),
	}
	pool := db.From(r).Pool()
	if err := repositories.NewDriverRepo(pool).Create(r, d); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.JSONError(r, http.StatusConflict, "unique_id_taken", "A driver with this unique_id already exists.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "driver.created", "driver", d.ID.String(), authhttp.AuditMeta(r), nil)
	return web.Created(d)
}

func DeleteDriver(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Driver not found.", nil)
	}
	pool := db.From(r).Pool()
	if err := repositories.NewDriverRepo(pool).Delete(r, p.OrgID, id); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "driver.deleted", "driver", id.String(), authhttp.AuditMeta(r), nil)
	return web.NoContent()
}

func ListMaintenances(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewMaintenanceRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items})
}

type maintenanceInput struct {
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	StartValue  float64 `json:"start_value"`
	PeriodValue float64 `json:"period_value"`
}

func StoreMaintenance(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[maintenanceInput]()
	if err != nil || strings.TrimSpace(in.Name) == "" || in.PeriodValue <= 0 || in.StartValue < 0 {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Valid name, start_value >= 0, and period_value > 0 are required.", nil)
	}
	if !slices.Contains([]string{"totalDistance", "odometer", "hours"}, in.Type) {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid maintenance type.", nil)
	}
	m := &models.Maintenance{
		OrganizationID: p.OrgID,
		Name:           strings.TrimSpace(in.Name),
		Type:           in.Type,
		StartValue:     in.StartValue,
		PeriodValue:    in.PeriodValue,
	}
	pool := db.From(r).Pool()
	if err := repositories.NewMaintenanceRepo(pool).Create(r, m); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.JSONError(r, http.StatusConflict, "name_taken", "A maintenance plan with this name already exists.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "maintenance.created", "maintenance", m.ID.String(), authhttp.AuditMeta(r), nil)
	return web.Created(m)
}

func DeleteMaintenance(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Maintenance plan not found.", nil)
	}
	pool := db.From(r).Pool()
	if err := repositories.NewMaintenanceRepo(pool).Delete(r, p.OrgID, id); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "maintenance.deleted", "maintenance", id.String(), authhttp.AuditMeta(r), nil)
	return web.NoContent()
}

func ListCalendars(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewCalendarRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items})
}

type calendarInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ICalData    string `json:"ical_data"`
}

func StoreCalendar(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[calendarInput]()
	if err != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.ICalData) == "" {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Name and iCal data are required.", nil)
	}
	c := &models.Calendar{
		OrganizationID: p.OrgID,
		Name:           strings.TrimSpace(in.Name),
		Description:    strings.TrimSpace(in.Description),
		ICalData:       strings.TrimSpace(in.ICalData),
	}
	if err := repositories.NewCalendarRepo(db.From(r).Pool()).Create(r, c); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.JSONError(r, http.StatusConflict, "name_taken", "A calendar with this name already exists.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	return web.Created(c)
}

func DeleteCalendar(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Calendar not found.", nil)
	}
	if err := repositories.NewCalendarRepo(db.From(r).Pool()).Delete(r, p.OrgID, id); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.NoContent()
}

func ListSavedCommands(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewSavedCommandRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items})
}

type savedCommandInput struct {
	Description string `json:"description"`
	Type        string `json:"type"`
	TextChannel bool   `json:"text_channel"`
}

func StoreSavedCommand(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	in, err := r.Bind[savedCommandInput]()
	if err != nil || strings.TrimSpace(in.Description) == "" || strings.TrimSpace(in.Type) == "" {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Description and command type are required.", nil)
	}
	sc := &models.SavedCommand{
		OrganizationID: p.OrgID,
		Description:    strings.TrimSpace(in.Description),
		Type:           strings.TrimSpace(in.Type),
		TextChannel:    in.TextChannel,
	}
	if err := repositories.NewSavedCommandRepo(db.From(r).Pool()).Create(r, sc); err != nil {
		if services.IsUniqueViolation(err) {
			return authhttp.JSONError(r, http.StatusConflict, "name_taken", "A saved command with this description already exists.", nil)
		}
		return authhttp.ErrorFromService(r, err)
	}
	return web.Created(sc)
}

func DeleteSavedCommand(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Saved command not found.", nil)
	}
	if err := repositories.NewSavedCommandRepo(db.From(r).Pool()).Delete(r, p.OrgID, id); err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.NoContent()
}

func ListEvents(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	q := r.URL.Query()
	cur, err := repositories.DecodeCursor(q.Get("cursor"))
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_failed", "Invalid pagination cursor.", nil)
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	unacked, _ := strconv.ParseBool(q.Get("unacked_only"))
	var devID *uuid.UUID
	if raw := strings.TrimSpace(q.Get("device_id")); raw != "" {
		if id, parseErr := uuid.Parse(raw); parseErr == nil {
			devID = &id
		}
	}

	items, next, err := repositories.NewEventRepo(db.From(r).Pool()).ListCursor(r, p, repositories.EventFilter{
		DeviceID:    devID,
		Type:        q.Get("type"),
		UnackedOnly: unacked,
		Cursor:      cur,
		Limit:       limit,
	})
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	return web.JSON(map[string]any{"data": items, "next_cursor": next})
}

func AcknowledgeEvent(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return authhttp.JSONError(r, http.StatusNotFound, "not_found", "Event not found.", nil)
	}
	pool := db.From(r).Pool()
	ev, err := repositories.NewEventRepo(pool).Acknowledge(r, p.OrgID, p.UserID, id)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	services.AppendAudit(r, pool, &p.OrgID, &p.UserID, "event.acknowledged", "event", strconv.FormatInt(id, 10), authhttp.AuditMeta(r), nil)
	return web.JSON(ev)
}
