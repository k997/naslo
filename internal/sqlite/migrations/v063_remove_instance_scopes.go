package migrations

// NAS Admin role is the management authority. Instance grants had no user
// subject and no remaining service-use consumer. Preserve all registrations,
// business data, and historical audit events; retire only the obsolete store.
const removeInstanceScopesV63 = `DROP TABLE instance_scope_grants`

func init() {
	register(Migration{Version: 63, SQL: removeInstanceScopesV63,
		VerifySQL: `SELECT NOT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'instance_scope_grants')`})
}
