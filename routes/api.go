package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/authhttp"
	"app/handlers/apiv1"
	"app/policies"
)

func API(route *routing.Router, _ *config.Config) {
	route.Get("/version", version)

	v1 := route.Prefix("/v1").Middleware(authhttp.RequireAuth{})
	v1.Get("/me", apiv1.Me)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersRead}).Get("/users", apiv1.ListUsers)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersRead}).Get("/users/{id}", apiv1.ShowUser)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersCreate}).Post("/users", apiv1.StoreUser)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersUpdate}).Patch("/users/{id}", apiv1.UpdateUser)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersDelete}).Delete("/users/{id}", apiv1.DeleteUser)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGroupsRead}).Get("/groups", apiv1.ListGroups)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGroupsManage}).Post("/groups", apiv1.StoreGroup)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGroupsManage}).Patch("/groups/{id}", apiv1.UpdateGroup)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGroupsManage}).Delete("/groups/{id}", apiv1.DeleteGroup)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermTokensManageSelf}).Get("/tokens", apiv1.ListTokens)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermTokensManageSelf}).Post("/tokens", apiv1.StoreToken)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermTokensManageSelf}).Delete("/tokens/{id}", apiv1.DestroyToken)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermAuditRead}).Get("/audit-logs", apiv1.ListAuditLogs)

	// Fleet domain CRUD (Step 03)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesRead}).Get("/devices", apiv1.ListDevices)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesWrite}).Post("/devices", apiv1.StoreDevice)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesRead}).Get("/devices/{id}", apiv1.ShowDevice)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesWrite}).Patch("/devices/{id}", apiv1.UpdateDevice)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesWrite}).Delete("/devices/{id}", apiv1.DeleteDevice)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermUsersUpdate}).Put("/devices/{id}/assignments", apiv1.ReplaceDeviceAssignments)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesWrite}).Put("/devices/{id}/geofences", apiv1.ReplaceDeviceGeofences)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDriversWrite}).Put("/devices/{id}/drivers", apiv1.ReplaceDeviceDrivers)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermMaintenancesWrite}).Put("/devices/{id}/maintenances", apiv1.ReplaceDeviceMaintenances)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermPositionsRead}).Get("/devices/{id}/positions", apiv1.ListDevicePositions)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesRead}).Get("/geofences/geojson", apiv1.GeofencesGeoJSON)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesWrite}).Get("/geofences/boundary/search", apiv1.SearchBoundaryGeofences)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesWrite}).Get("/geofences/boundary/reverse", apiv1.ReverseBoundaryGeofence)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesRead}).Get("/geofences", apiv1.ListGeofences)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesWrite}).Post("/geofences", apiv1.StoreGeofence)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesRead}).Get("/geofences/{id}", apiv1.ShowGeofence)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesWrite}).Patch("/geofences/{id}", apiv1.UpdateGeofence)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermGeofencesWrite}).Delete("/geofences/{id}", apiv1.DeleteGeofence)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDriversRead}).Get("/drivers", apiv1.ListDrivers)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDriversWrite}).Post("/drivers", apiv1.StoreDriver)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDriversWrite}).Delete("/drivers/{id}", apiv1.DeleteDriver)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermMaintenancesRead}).Get("/maintenances", apiv1.ListMaintenances)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermMaintenancesWrite}).Post("/maintenances", apiv1.StoreMaintenance)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermMaintenancesWrite}).Delete("/maintenances/{id}", apiv1.DeleteMaintenance)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermCalendarsRead}).Get("/calendars", apiv1.ListCalendars)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermCalendarsWrite}).Post("/calendars", apiv1.StoreCalendar)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermCalendarsWrite}).Delete("/calendars/{id}", apiv1.DeleteCalendar)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermCommandsRead}).Get("/saved-commands", apiv1.ListSavedCommands)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermCommandsManage}).Post("/saved-commands", apiv1.StoreSavedCommand)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermCommandsManage}).Delete("/saved-commands/{id}", apiv1.DeleteSavedCommand)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermCommandsRead}).Get("/commands", apiv1.ListCommands)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermCommandsSend}).Post("/commands", apiv1.SendCommand)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports/route", apiv1.ReportsRoute)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports/trips", apiv1.ReportsTrips)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports/stops", apiv1.ReportsStops)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports/summary", apiv1.ReportsSummary)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports/events", apiv1.ReportsEvents)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports/route.csv", apiv1.ReportsRouteCSV)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports/trips.csv", apiv1.ReportsTripsCSV)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermReportsRead}).Get("/reports/summary.xlsx", apiv1.ReportsSummaryXLSX)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermEventsRead}).Get("/events", apiv1.ListEvents)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermEventsAcknowledge}).Post("/events/acknowledge-bulk", apiv1.AcknowledgeEventsBulk)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermEventsAcknowledge}).Post("/events/{id}/acknowledge", apiv1.AcknowledgeEvent)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermNotificationsRead}).Get("/notification-rules", apiv1.ListNotificationRules)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermNotificationsManage}).Post("/notification-rules", apiv1.StoreNotificationRule)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermNotificationsManage}).Patch("/notification-rules/{id}", apiv1.ToggleNotificationRule)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermNotificationsManage}).Delete("/notification-rules/{id}", apiv1.DeleteNotificationRule)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermNotificationsRead}).Get("/notification-deliveries", apiv1.ListNotificationDeliveries)

	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesRead}).Get("/map/bootstrap", apiv1.MapBootstrap)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermDevicesRead}).Get("/map/delta", apiv1.MapSnapshotDelta)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermAuditRead}).Get("/ingest/status", apiv1.IngestStatus)
	v1.Middleware(authhttp.RequirePermission{Permission: policies.PermAuditRead}).Get("/pipeline/status", apiv1.PipelineStatus)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
