package api

import "context"

// LifecycleRejectionAuditor records identified management requests rejected before
// reaching the provider (naslo-kzgr AC3). Its failure must not change the authorization result.
type LifecycleRejectionAuditor func(ctx context.Context, actor, target, action string, cause error)
