package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_auth_orgs_users_rbac", Run: createAuthOrgsUsersRBAC},
	{Name: "0001_01_01_000001_create_sessions_table", Run: createSessionsTable},
	{Name: "0001_01_01_000002_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000003_create_jobs_table", Run: createJobsTable},
	{Name: "0001_01_01_000004_create_fleet_domain_schema", Run: createFleetDomainSchema},
	{Name: "0001_01_01_000005_create_notifications_and_rules", Run: createNotificationsAndRules},
}
