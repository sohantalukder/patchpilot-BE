-- Staff incident holds (ADR-0021). Changes go through the two SECURITY
-- DEFINER functions only; admin-api has no UPDATE on deployments.

-- name: StaffHoldDeployment :one
SELECT staff_hold_deployment(sqlc.arg(org_id)::uuid, sqlc.arg(deployment_id)::uuid, sqlc.arg(staff_id)::uuid, sqlc.arg(staff_name)::text, sqlc.arg(reason)::text, sqlc.arg(request_id)::text)::uuid AS hold_id;

-- name: StaffReleaseHold :one
SELECT staff_release_hold(sqlc.arg(hold_id)::uuid, sqlc.arg(staff_id)::uuid, sqlc.arg(note)::text, sqlc.arg(request_id)::text)::uuid AS org_id;

-- name: StaffListHolds :many
SELECT id, org_id, deployment_id, staff_name, reason, held_at, released_at, release_note
FROM deployment_holds
ORDER BY (released_at IS NULL) DESC, held_at DESC
LIMIT 100;
