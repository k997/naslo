package contentcore

import (
	"context"
	"fmt"

	"naslo/internal/assembly"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
)

// identityAdminLifecycleAdapter keeps the USER state write and audit in the
// identity adapter, then runs the assembly's post-commit disable propagation
// (cmd/nasd(已退役,naslo-mht4)/identity_admin_lifecycle.go 同款;SMB 协议腿在 Core 缺席,传
// 播链见 Assembly.propagateDisabledPrincipal 注释)。The API handler is
// constructed before Assembly is complete, so the accessor resolves the
// finished assembly when a request arrives.
type identityAdminLifecycleAdapter struct {
	assembly.UserAdminAdapter
	loadAssembly func() *Assembly
}

func (a identityAdminLifecycleAdapter) SetUserState(ctx context.Context, actorUID, uid, state string) error {
	if err := a.UserAdminAdapter.SetUserState(ctx, actorUID, uid, state); err != nil {
		return err
	}
	if state != identity.StateDisabled {
		return nil
	}
	asm := a.loadAssembly()
	if asm == nil {
		return errs.E(errs.CodeOperationUncertain,
			"contentd: account state was disabled but lifecycle propagation is unavailable",
			"principal", uid)
	}
	if err := asm.propagateDisabledPrincipal(ctx, uid); err != nil {
		if errs.Is(err, errs.CodeOperationUncertain) {
			return err
		}
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("contentd: account state is disabled but lifecycle propagation could not be completed: %v", err),
			"principal", uid)
	}
	return nil
}
