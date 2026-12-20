-- name: ListConfirmedRegistrationsForBracket :many
SELECT
    r.id,
    r.tournament_id,
    r.player_id,
    r.partner_id,
    r.looking_for_partner,
    r.status,
    r.seed,
    r.waitlist_position,
    r.created_at,
    r.confirmed_at,
    r.cancelled_at,
    pu.first_name AS player_first_name,
    pu.last_name AS player_last_name,
    pp.level AS player_level,
    pp.rating AS player_rating,
    pp.slug AS player_slug,
    partner_u.first_name AS partner_first_name,
    partner_u.last_name AS partner_last_name,
    partner_p.rating AS partner_rating
FROM registrations r
JOIN users pu ON pu.id = r.player_id
JOIN profiles pp ON pp.user_id = r.player_id
LEFT JOIN users partner_u ON partner_u.id = r.partner_id
LEFT JOIN profiles partner_p ON partner_p.user_id = r.partner_id
WHERE r.tournament_id = $1
  AND r.status = 'confirmed'
ORDER BY r.seed ASC NULLS LAST, r.created_at ASC;

-- name: SetTournamentBracketDraft :one
UPDATE tournaments
SET bracket_status = 'draft',
    bracket_published_at = NULL,
    bracket_version = bracket_version + 1,
    bracket_third_place = $2,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: PublishTournamentBracket :one
UPDATE tournaments
SET bracket_status = 'published',
    bracket_published_at = now(),
    updated_at = now()
WHERE id = $1
  AND bracket_status IN ('draft', 'published')
RETURNING *;

-- name: ClearTournamentBracket :one
UPDATE tournaments
SET bracket_status = 'none',
    bracket_published_at = NULL,
    bracket_version = bracket_version + 1,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: ReopenTournamentPlay :one
UPDATE tournaments
SET status = CASE
        WHEN status IN ('live', 'completed') THEN 'scheduled'::tournament_status
        ELSE status
    END,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: ResetMatchPlayState :exec
UPDATE matches
SET status = CASE
        WHEN is_bye THEN 'bye'::match_status
        ELSE 'scheduled'::match_status
    END,
    score_sets = NULL,
    score_text = NULL,
    winner_side = CASE WHEN is_bye THEN winner_side ELSE NULL END,
    version = version + 1,
    updated_at = now()
WHERE id = $1;

-- name: ClearMatchByeFlag :exec
UPDATE matches
SET is_bye = false,
    winner_side = NULL,
    status = 'scheduled',
    updated_at = now()
WHERE id = $1;

-- name: CountResultMatches :one
SELECT COUNT(*)::int AS count
FROM matches
WHERE tournament_id = $1
  AND status IN ('completed', 'walkover', 'disqualified');

-- name: CountOpenPlayableMatches :one
SELECT COUNT(*)::int AS count
FROM matches m
WHERE m.tournament_id = $1
  AND m.is_bye = false
  AND m.status IN ('scheduled', 'live')
  AND EXISTS (
      SELECT 1 FROM match_sides s1
      WHERE s1.match_id = m.id AND s1.side = 1 AND s1.player_id IS NOT NULL
  )
  AND EXISTS (
      SELECT 1 FROM match_sides s2
      WHERE s2.match_id = m.id AND s2.side = 2 AND s2.player_id IS NOT NULL
  );

-- name: DeleteMatchesByTournament :exec
DELETE FROM matches WHERE tournament_id = $1;

-- name: CreateMatch :one
INSERT INTO matches (
    tournament_id, bracket_key, stage, round_index, position, round_label,
    status, winner_side, is_bye, next_slot, loser_next_slot
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11
)
RETURNING *;

-- name: UpdateMatchLinks :one
UPDATE matches
SET next_match_id = $2,
    next_slot = $3,
    loser_next_match_id = $4,
    loser_next_slot = $5,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CreateMatchSide :one
INSERT INTO match_sides (
    match_id, side, player_id, partner_id, registration_id, seed, label, is_bye
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: GetMatchByID :one
SELECT * FROM matches WHERE id = $1;

-- name: LockMatchByID :one
SELECT * FROM matches WHERE id = $1 FOR UPDATE;

-- name: GetMatchByTournamentKey :one
SELECT * FROM matches
WHERE tournament_id = $1 AND bracket_key = $2;

-- name: ListMatchesByTournament :many
SELECT * FROM matches
WHERE tournament_id = $1
ORDER BY
    CASE stage
        WHEN 'group' THEN 0
        WHEN 'main' THEN 1
        WHEN 'playoff' THEN 2
        WHEN 'lower' THEN 3
        WHEN 'third_place' THEN 4
        WHEN 'grand_final' THEN 5
        ELSE 6
    END,
    round_index ASC,
    position ASC;

-- name: GetTournamentMatchesFingerprint :one
-- Cheap revision for live polling / SSE. Side advances bump a finished match version,
-- so clients refetch the full list when this fingerprint changes.
SELECT
    COALESCE(COUNT(*)::bigint, 0)::bigint AS match_count,
    COALESCE(SUM(version)::bigint, 0)::bigint AS version_sum,
    COALESCE(MAX(updated_at), 'epoch'::timestamptz)::timestamptz AS max_updated_at
FROM matches
WHERE tournament_id = $1;

-- name: ListMatchSidesByTournament :many
SELECT ms.*
FROM match_sides ms
JOIN matches m ON m.id = ms.match_id
WHERE m.tournament_id = $1
ORDER BY m.round_index ASC, m.position ASC, ms.side ASC;

-- name: ListMatchSidesByMatchIDs :many
SELECT *
FROM match_sides
WHERE match_id = ANY($1::uuid[])
ORDER BY match_id, side;

-- name: UpdateMatchSidePlayers :one
UPDATE match_sides
SET player_id = $3,
    partner_id = $4,
    registration_id = $5,
    seed = $6,
    label = $7,
    is_bye = $8
WHERE match_id = $1 AND side = $2
RETURNING *;

-- name: ClearMatchSidePlayers :one
UPDATE match_sides
SET player_id = NULL,
    partner_id = NULL,
    registration_id = NULL,
    seed = NULL,
    label = $3,
    is_bye = false,
    manual = false
WHERE match_id = $1 AND side = $2
RETURNING *;

-- name: GetMatchSideManual :one
SELECT manual
FROM match_sides
WHERE match_id = $1 AND side = $2;

-- name: SetMatchSideManual :exec
UPDATE match_sides
SET manual = $3
WHERE match_id = $1 AND side = $2;

-- name: TouchOpenMatch :exec
UPDATE matches
SET version = version + 1,
    updated_at = now()
WHERE id = $1
  AND status IN ('scheduled', 'live', 'bye');

-- name: ReopenByeMatch :exec
UPDATE matches
SET status = 'scheduled',
    is_bye = false,
    winner_side = NULL,
    version = version + 1,
    updated_at = now()
WHERE id = $1
  AND status = 'bye'
  AND score_text IS NULL
  AND score_sets IS NULL;

-- name: CountFinishedMatchSidesForRegistration :one
SELECT COUNT(*)::int AS count
FROM match_sides ms
JOIN matches m ON m.id = ms.match_id
WHERE ms.registration_id = $1
  AND m.status IN ('completed', 'walkover', 'disqualified');

-- name: ListOpenMatchSidesForRegistration :many
SELECT ms.id, ms.match_id, ms.side, ms.player_id, ms.partner_id, ms.registration_id, ms.seed, ms.label, ms.is_bye
FROM match_sides ms
JOIN matches m ON m.id = ms.match_id
WHERE ms.registration_id = $1
  AND m.status IN ('scheduled', 'live', 'bye');

-- name: SubmitMatchResult :one
-- First finish: scheduled/live. Correction: completed/walkover/disqualified with matching version
-- (service layer refuses if the next-round match already has a result).
UPDATE matches
SET status = $2,
    score_sets = $3,
    score_text = $4,
    winner_side = $5,
    version = version + 1,
    updated_at = now()
WHERE id = $1
  AND version = $6
  AND status IN ('scheduled', 'live', 'completed', 'walkover', 'disqualified')
RETURNING *;

-- name: CancelMatch :one
UPDATE matches
SET status = 'cancelled',
    score_sets = NULL,
    score_text = NULL,
    winner_side = NULL,
    version = version + 1,
    updated_at = now()
WHERE id = $1
  AND version = $2
  AND status IN ('scheduled', 'live')
RETURNING *;

-- name: UpdateMatchSchedule :one
UPDATE matches
SET scheduled_at = $2,
    court = $3,
    updated_at = now()
WHERE id = $1
  AND status IN ('scheduled', 'live', 'bye')
RETURNING *;

-- name: SetMatchStatus :one
UPDATE matches
SET status = $2,
    updated_at = now()
WHERE id = $1
  AND status IN ('scheduled', 'live')
RETURNING *;

-- name: SetMatchBracketState :one
UPDATE matches
SET status = $2,
    is_bye = $3,
    winner_side = $4,
    version = version + 1,
    updated_at = now()
WHERE id = $1
  AND status IN ('scheduled', 'bye', 'live')
RETURNING *;

-- name: ListOrganizerMatches :many
SELECT
    m.*,
    t.slug AS tournament_slug,
    t.title AS tournament_title,
    t.type AS tournament_type
FROM matches m
JOIN tournaments t ON t.id = m.tournament_id
WHERE t.club_id = $1
  AND m.status <> 'bye'
ORDER BY
    CASE m.status
        WHEN 'live' THEN 0
        WHEN 'scheduled' THEN 1
        WHEN 'completed' THEN 2
        WHEN 'walkover' THEN 3
        WHEN 'disqualified' THEN 3
        ELSE 4
    END,
    m.scheduled_at ASC NULLS LAST,
    m.created_at ASC;

-- name: ListMatchIDsByPlayer :many
SELECT DISTINCT m.id
FROM matches m
JOIN match_sides ms ON ms.match_id = m.id
WHERE m.status <> 'bye'
  AND (ms.player_id = $1 OR ms.partner_id = $1)
ORDER BY m.id;
