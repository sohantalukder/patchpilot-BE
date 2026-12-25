-- Staff incident holds as the organization sees them (ADR-0021).

-- name: OpenHold :one
SELECT staff_name, reason, held_at FROM deployment_holds
WHERE org_id = $1 AND deployment_id = $2 AND released_at IS NULL;
