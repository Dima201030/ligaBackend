-- name: InsertAuditLog :one
INSERT INTO audit_log (actor_id, action, entity, entity_id, diff, ip, user_agent)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, actor_id, action, entity, entity_id, diff, ip, user_agent, created_at;

-- name: ListClubOrganizerAuditLogs :many
-- Journal of recorded actions for one club.
-- club_id is compared as uuid: passing text made the journal fail with uuid = text.
-- Older rows may omit diff.club_id; those are matched through the tournament,
-- match, player profile, or a deleted tournament whose actor belongs to the club.
SELECT
    a.id,
    a.actor_id,
    a.action,
    a.entity,
    a.entity_id,
    a.diff,
    a.ip,
    a.user_agent,
    a.created_at,
    u.email AS actor_email,
    u.first_name AS actor_first_name,
    u.last_name AS actor_last_name
FROM audit_log a
LEFT JOIN users u ON u.id = a.actor_id
WHERE (
    (a.diff->>'club_id') = sqlc.arg(club_id)::text
    OR (
        a.entity = 'tournament'
        AND EXISTS (
            SELECT 1 FROM tournaments t
            WHERE t.id::text = a.entity_id
              AND t.club_id = sqlc.arg(club_id)::uuid
        )
    )
    OR (
        a.entity = 'match'
        AND EXISTS (
            SELECT 1
            FROM matches m
            JOIN tournaments t ON t.id = m.tournament_id
            WHERE m.id::text = a.entity_id
              AND t.club_id = sqlc.arg(club_id)::uuid
        )
    )
    OR (
        a.entity = 'club'
        AND a.entity_id = sqlc.arg(club_id)::text
    )
    OR (
        COALESCE(a.diff->>'club_id', '') = ''
        AND a.entity = 'user'
        AND EXISTS (
            SELECT 1 FROM profiles p
            WHERE p.user_id::text = a.entity_id
              AND p.club_id = sqlc.arg(club_id)::uuid
        )
    )
    OR (
        COALESCE(a.diff->>'club_id', '') = ''
        AND a.entity = 'tournament'
        AND NOT EXISTS (
            SELECT 1 FROM tournaments t
            WHERE t.id::text = a.entity_id
        )
        AND EXISTS (
            SELECT 1 FROM club_memberships m
            WHERE m.user_id = a.actor_id
              AND m.club_id = sqlc.arg(club_id)::uuid
              AND m.status = 'active'
        )
    )
)
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountClubOrganizerAuditLogs :one
SELECT COUNT(*)::bigint AS count
FROM audit_log a
WHERE (
    (a.diff->>'club_id') = sqlc.arg(club_id)::text
    OR (
        a.entity = 'tournament'
        AND EXISTS (
            SELECT 1 FROM tournaments t
            WHERE t.id::text = a.entity_id
              AND t.club_id = sqlc.arg(club_id)::uuid
        )
    )
    OR (
        a.entity = 'match'
        AND EXISTS (
            SELECT 1
            FROM matches m
            JOIN tournaments t ON t.id = m.tournament_id
            WHERE m.id::text = a.entity_id
              AND t.club_id = sqlc.arg(club_id)::uuid
        )
    )
    OR (
        a.entity = 'club'
        AND a.entity_id = sqlc.arg(club_id)::text
    )
    OR (
        COALESCE(a.diff->>'club_id', '') = ''
        AND a.entity = 'user'
        AND EXISTS (
            SELECT 1 FROM profiles p
            WHERE p.user_id::text = a.entity_id
              AND p.club_id = sqlc.arg(club_id)::uuid
        )
    )
    OR (
        COALESCE(a.diff->>'club_id', '') = ''
        AND a.entity = 'tournament'
        AND NOT EXISTS (
            SELECT 1 FROM tournaments t
            WHERE t.id::text = a.entity_id
        )
        AND EXISTS (
            SELECT 1 FROM club_memberships m
            WHERE m.user_id = a.actor_id
              AND m.club_id = sqlc.arg(club_id)::uuid
              AND m.status = 'active'
        )
    )
);
