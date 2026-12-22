-- name: GetIntegrationSessionChange :one
SELECT * FROM integration_session_changes WHERE kind=? AND session_id=?;

-- name: ListIntegrationSessionChangesOfPrincipal :many
SELECT * FROM integration_session_changes WHERE kind=? AND app_instance_uid=? AND principal_uid=? ORDER BY session_id;

-- name: StartIntegrationSessionChange :execrows
INSERT INTO integration_session_changes (kind,session_id,operation_uid,app_instance_uid,principal_uid,backend_user_id,old_ref,new_ref,phase,updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?);

-- name: SetIntegrationSessionChangePhase :execrows
UPDATE integration_session_changes SET phase=@phase,updated_at=@updated_at WHERE kind=@kind AND session_id=@session_id AND operation_uid=@operation_uid AND phase=@expected_phase;

-- name: DeleteIntegrationSessionChange :execrows
DELETE FROM integration_session_changes WHERE kind=@kind AND session_id=@session_id AND operation_uid=@operation_uid AND phase=@expected_phase;

-- name: PublishJellyfinSessionBinding :execrows
UPDATE jellyfin_session_bindings SET app_instance_uid=@app_instance_uid,principal_uid=@principal_uid,backend_session_ref=@backend_session_ref,updated_at=@updated_at
WHERE session_id=@session_id AND backend_session_ref=@expected_ref;

-- name: PublishImmichSessionBinding :execrows
UPDATE immich_session_bindings SET app_instance_uid=@app_instance_uid,principal_uid=@principal_uid,backend_session_ref=@backend_session_ref,updated_at=@updated_at
WHERE session_id=@session_id AND backend_session_ref=@expected_ref;

-- name: DeleteJellyfinSessionBindingIfRef :execrows
DELETE FROM jellyfin_session_bindings WHERE session_id=? AND backend_session_ref=?;

-- name: DeleteImmichSessionBindingIfRef :execrows
DELETE FROM immich_session_bindings WHERE session_id=? AND backend_session_ref=?;
