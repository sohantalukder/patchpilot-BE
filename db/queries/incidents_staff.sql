-- Staff incident holds (ADR-0021). Changes go through the two SECURITY
-- DEFINER functions only; admin-api has no UPDATE on deployments.

-- name: StaffHoldDeployment :one
SELECT staff_hold_deployment(sqlc.arg(org_id)::uuid, sqlc.arg(deployment_id)::uuid, sqlc.arg(staff_id)::uuid, sqlc.arg(staff_name)::text, sqlc.arg(reason)::text, sqlc.arg(request_id)::text)::uuid AS hold_id;

-- name: StaffReleaseHold :one
SELECT staff_release_hold(sqlc.arg(hold_id)::uuid, sqlc.arg(staff_id)::uuid, sqlc.arg(note)::text, sqlc.arg(request_id)::text)::uuid AS org_id;

-- name: StaffListHolds :many
-- One page, open holds first, then newest first, by (open, held_at, id) below
-- an optional cursor. search matches the reason or who held it.
SELECT id, org_id, deployment_id, staff_name, reason, held_at, released_at, release_note
FROM deployment_holds
WHERE (sqlc.narg(before_time)::timestamptz IS NULL
       OR (released_at IS NULL, held_at, id) < (sqlc.narg(before_open)::bool, sqlc.narg(before_time)::timestamptz, sqlc.narg(before_id)::uuid))
  AND (sqlc.arg(search)::text = '' OR reason ILIKE sqlc.arg(search)::text OR staff_name ILIKE sqlc.arg(search)::text)
ORDER BY (released_at IS NULL) DESC, held_at DESC, id DESC
LIMIT sqlc.arg(max_rows);