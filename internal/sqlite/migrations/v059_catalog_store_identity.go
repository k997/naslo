package migrations

// v59: bind a subscribed catalog source to the stable store identity first
// observed in its v2 document. The empty string is the explicit legacy/unbound
// state for pre-v2 sources; removing and re-adding creates a new binding.
const catalogStoreIdentityV59 = `ALTER TABLE app_catalog_sources ADD COLUMN store_id TEXT NOT NULL DEFAULT ''`

func init() { register(Migration{Version: 59, SQL: catalogStoreIdentityV59}) }
