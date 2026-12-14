-- name: InsertAuditLog :one
INSERT INTO audit_log (actor_id, action, entity, entity_id, diff, ip, user_agent)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, actor_id, action, entity, entity_id, diff, ip, user_agent, created_at;

-- name: ListClubOrganizerAuditLogs :many
-- Owner journal of organizer mutations for one club.
-- Scoped via diff.club_id or tournament/match entity ownership.
-- Excludes actors who are active owners of this club (focus: organizers).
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
    a.action LIKE 'tournament.%'
    OR a.action LIKE 'bracket.%'
    OR a.action LIKE 'match.%'
    OR a.action LIKE 'application.%'
    OR a.action LIKE 'player.%'
    OR a.action LIKE 'membership.%'
    OR a.action LIKE 'registration.%'
    OR a.action LIKE 'rating.%'
    OR a.action LIKE 'news.%'
    OR a.action LIKE 'event.%'
    OR a.action LIKE 'page.%'
    OR a.action LIKE 'club.%'
    OR a.action LIKE 'court.%'
)
AND (
    (a.diff->>'club_id') = sqlc.arg(club_id)::text
    OR (
        a.entity = 'tournament'
        AND EXISTS (
            SELECT 1 FROM tournaments t
            WHERE t.id::text = a.entity_id
              AND t.club_id = sqlc.arg(club_id)
        )
    )
    OR (
        a.entity = 'match'
        AND EXISTS (
            SELECT 1
            FROM matches m
            JOIN tournaments t ON t.id = m.tournament_id
            WHERE m.id::text = a.entity_id
              AND t.club_id = sqlc.arg(club_id)
        )
    )
)
AND NOT EXISTS (
    SELECT 1 FROM club_memberships om
    WHERE om.user_id = a.actor_id
      AND om.club_id = sqlc.arg(club_id)
      AND om.role = 'owner'
      AND om.status = 'active'
)
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountClubOrganizerAuditLogs :one
SELECT COUNT(*)::bigint AS count
FROM audit_log a
WHERE (
    a.action LIKE 'tournament.%'
    OR a.action LIKE 'bracket.%'
    OR a.action LIKE 'match.%'
    OR a.action LIKE 'application.%'
    OR a.action LIKE 'player.%'
    OR a.action LIKE 'membership.%'
    OR a.action LIKE 'registration.%'
    OR a.action LIKE 'rating.%'
    OR a.action LIKE 'news.%'
    OR a.action LIKE 'event.%'
    OR a.action LIKE 'page.%'
    OR a.action LIKE 'club.%'
    OR a.action LIKE 'court.%'
)
AND (
    (a.diff->>'club_id') = sqlc.arg(club_id)::text
    OR (
        a.entity = 'tournament'
        AND EXISTS (
            SELECT 1 FROM tournaments t
            WHERE t.id::text = a.entity_id
              AND t.club_id = sqlc.arg(club_id)
        )
    )
    OR (
        a.entity = 'match'
        AND EXISTS (
            SELECT 1
            FROM matches m
            JOIN tournaments t ON t.id = m.tournament_id
            WHERE m.id::text = a.entity_id
              AND t.club_id = sqlc.arg(club_id)
        )
    )
)
AND NOT EXISTS (
    SELECT 1 FROM club_memberships om
    WHERE om.user_id = a.actor_id
      AND om.club_id = sqlc.arg(club_id)
      AND om.role = 'owner'
      AND om.status = 'active'
);
