-- name: CreateIdentityMergeConflict :one
INSERT INTO identity_merge_conflicts (
    status, reason, email, provider, provider_uid,
    proposed_first_name, proposed_last_name, proposed_phone,
    candidate_user_id, note, created_by
) VALUES (
    'open', $1, $2, $3, $4,
    $5, $6, $7,
    $8, $9, $10
)
RETURNING
    id, status, reason, email, provider, provider_uid,
    proposed_first_name, proposed_last_name, proposed_phone,
    candidate_user_id, note, created_by, resolved_by, resolved_at,
    resolution_note, created_at, updated_at;

-- name: GetIdentityMergeConflict :one
SELECT
    id, status, reason, email, provider, provider_uid,
    proposed_first_name, proposed_last_name, proposed_phone,
    candidate_user_id, note, created_by, resolved_by, resolved_at,
    resolution_note, created_at, updated_at
FROM identity_merge_conflicts
WHERE id = $1;

-- name: GetOpenIdentityMergeConflictByProviderUID :one
SELECT
    id, status, reason, email, provider, provider_uid,
    proposed_first_name, proposed_last_name, proposed_phone,
    candidate_user_id, note, created_by, resolved_by, resolved_at,
    resolution_note, created_at, updated_at
FROM identity_merge_conflicts
WHERE provider = $1 AND provider_uid = $2 AND status = 'open';

-- name: ListIdentityMergeConflicts :many
SELECT
    id, status, reason, email, provider, provider_uid,
    proposed_first_name, proposed_last_name, proposed_phone,
    candidate_user_id, note, created_by, resolved_by, resolved_at,
    resolution_note, created_at, updated_at
FROM identity_merge_conflicts
WHERE (
    sqlc.narg(status)::text IS NULL
    OR status = sqlc.narg(status)::text
)
ORDER BY
    CASE status WHEN 'open' THEN 0 ELSE 1 END,
    created_at DESC
LIMIT sqlc.arg(result_limit);

-- name: ResolveIdentityMergeConflict :one
UPDATE identity_merge_conflicts
SET
    status = $2,
    resolved_by = $3,
    resolved_at = now(),
    resolution_note = $4,
    candidate_user_id = COALESCE($5, candidate_user_id),
    updated_at = now()
WHERE id = $1 AND status = 'open'
RETURNING
    id, status, reason, email, provider, provider_uid,
    proposed_first_name, proposed_last_name, proposed_phone,
    candidate_user_id, note, created_by, resolved_by, resolved_at,
    resolution_note, created_at, updated_at;

-- name: FindClubPlayersByPhoneDigits :many
-- Phone is a hint only for identity merge (MP-188): never auto-link.
SELECT
    u.id,
    u.email,
    u.first_name,
    u.last_name,
    u.status AS user_status,
    p.slug,
    p.level,
    p.phone,
    p.player_status
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.club_id = sqlc.arg(club_id)
  AND u.role = 'player'
  AND u.status IN ('pending', 'approved')
  AND p.player_status IN ('active', 'blocked')
  AND NOT (u.first_name = 'Удалённый' AND u.last_name = 'аккаунт')
  AND NULLIF(regexp_replace(COALESCE(p.phone, ''), '[^0-9]', '', 'g'), '') IS NOT NULL
  AND right(regexp_replace(p.phone, '[^0-9]', '', 'g'), 10) = sqlc.arg(phone_digits)
ORDER BY u.created_at ASC
LIMIT 10;
