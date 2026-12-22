package storage

import (
	"context"
	"database/sql"

	"naslo/internal/errs"
)

// CreateManagedSpaceWithMountIntent writes the product row, creation audit,
// managed binding, and PENDING mount intent in one database transaction.
// Mounting and fstab persistence remain the separate SettleMount effect. If
// that effect or its final CAS is uncertain, the complete managed ledger and
// PENDING intent remain available for an explicit SettleMount retry.
func CreateManagedSpaceWithMountIntent(ctx context.Context, db ControlDB, spaceSpec SpaceSpec,
	audit SpaceAuditFact, bindingSpec BindingSpec, mountSpec RecordMountSpec) (Space, Binding, MountRecord, error) {
	spaceSpec, err := spaceSpec.validate()
	if err != nil {
		return Space{}, Binding{}, MountRecord{}, err
	}
	if spaceSpec.Management != ManagementExternal {
		return Space{}, Binding{}, MountRecord{}, errs.E(errs.CodeSchemaInvalid,
			"managed space creation must start from External before its atomic adoption", "field", "management")
	}
	if mountSpec.SpaceID != "" {
		return Space{}, Binding{}, MountRecord{}, errs.E(errs.CodeSchemaInvalid,
			"mount intent spaceID is assigned by managed space creation", "field", "spaceID")
	}
	bindingSpec, err = bindingSpec.validate()
	if err != nil {
		return Space{}, Binding{}, MountRecord{}, err
	}
	mountSpec, err = normalizeRecordMountSpec(mountSpec, false)
	if err != nil {
		return Space{}, Binding{}, MountRecord{}, err
	}

	var space Space
	var binding Binding
	var mount MountRecord
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		created, err := createSpaceTx(ctx, tx, spaceSpec)
		if err != nil {
			return err
		}
		if err := appendSpaceAuditTx(ctx, tx, audit, auditActionStorageCreate, created.UID); err != nil {
			return err
		}
		binding, err = adoptSpaceTx(ctx, tx, created.UID, created.EntityVersion, bindingSpec)
		if err != nil {
			return err
		}
		mountSpec.SpaceID = created.UID
		mount, err = recordMountTx(ctx, tx, mountSpec)
		if err != nil {
			return err
		}
		space, err = getSpace(ctx, tx, created.UID)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return Space{}, Binding{}, MountRecord{}, err
	}
	return space, binding, mount, nil
}
