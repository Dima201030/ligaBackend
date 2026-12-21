-- name: GetLatestRatingConfig :one
SELECT id, club_id, season, version, coefficients, active_from, created_by, created_at
FROM rating_configs
WHERE club_id = $1 AND season = $2
ORDER BY version DESC
LIMIT 1;

-- name: InsertRatingConfig :one
INSERT INTO rating_configs (club_id, season, version, coefficients, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetRatingConfigByID :one
SELECT id, club_id, season, version, coefficients, active_from, created_by, created_at
FROM rating_configs
WHERE id = $1;

-- name: InsertRatingEvent :one
INSERT INTO rating_events (
    player_id, match_id, tournament_id, kind, discipline,
    points_delta, rating_delta, rating_after, points_after,
    config_id, reason, created_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
)
RETURNING *;

-- name: RatingEventExistsForMatch :one
SELECT EXISTS(
    SELECT 1 FROM rating_events
    WHERE match_id = $1 AND player_id = $2 AND kind = 'match'
)::bool AS exists;

-- name: ListMatchRatingEventsByMatch :many
SELECT id, player_id, match_id, tournament_id, kind, discipline,
       points_delta, rating_delta, rating_after, points_after,
       config_id, reason, created_by, created_at
FROM rating_events
WHERE match_id = $1 AND kind = 'match'
ORDER BY created_at ASC, id ASC;

-- name: DeleteMatchRatingEventsByMatch :exec
DELETE FROM rating_events
WHERE match_id = $1 AND kind = 'match';

-- name: RatingEventExistsForTournament :one
SELECT EXISTS(
    SELECT 1 FROM rating_events
    WHERE tournament_id = $1 AND player_id = $2 AND kind = 'tournament'
)::bool AS exists;

-- name: ListTournamentRatingEventPlayers :many
SELECT DISTINCT player_id
FROM rating_events
WHERE tournament_id = $1 AND kind = 'tournament';

-- name: DeleteTournamentRatingEvents :exec
DELETE FROM rating_events
WHERE tournament_id = $1 AND kind = 'tournament';

-- name: ListRatingEventsByPlayer :many
SELECT id, player_id, match_id, tournament_id, kind, discipline,
       points_delta, rating_delta, rating_after, points_after,
       config_id, reason, created_by, created_at
FROM rating_events
WHERE player_id = $1
ORDER BY created_at DESC
LIMIT $2;

-- name: ListTournamentPointEventsInWindow :many
-- Points follow the player's profile club. Tournament club is ignored so a
-- nightly recalc of another club cannot drop results the player earned elsewhere.
-- Events whose tournament was deleted stay out, same as the previous window query.
SELECT e.player_id, e.points_delta, e.tournament_id, e.discipline, e.created_at
FROM rating_events e
JOIN profiles p ON p.user_id = e.player_id
JOIN tournaments t ON t.id = e.tournament_id
WHERE e.kind = 'tournament'
  AND p.club_id = $1
  AND e.created_at >= $2
ORDER BY e.player_id, e.points_delta DESC;

-- name: ApplyProfileRatingDelta :one
UPDATE profiles
SET rating = sqlc.arg(rating),
    points = sqlc.arg(points),
    matches_played = matches_played + sqlc.arg(matches_inc),
    wins = wins + sqlc.arg(wins_inc),
    losses = losses + sqlc.arg(losses_inc),
    updated_at = now()
WHERE user_id = sqlc.arg(user_id)
RETURNING *;

-- name: SetProfilePoints :one
UPDATE profiles
SET points = $2, updated_at = now()
WHERE user_id = $1
RETURNING *;

-- name: SetProfilePointsBreakdown :one
UPDATE profiles
SET singles_points = sqlc.arg(singles_points),
    doubles_points = sqlc.arg(doubles_points),
    points = sqlc.arg(singles_points)::int + sqlc.arg(doubles_points)::int,
    updated_at = now()
WHERE user_id = sqlc.arg(user_id)
RETURNING *;

-- name: LockProfileForUpdate :one
SELECT user_id, club_id, phone, level, slug, gender, city, bio, avatar_url, avatar_file_id, player_status,
       rating, points, singles_points, doubles_points, matches_played, wins, losses, created_at, updated_at
FROM profiles
WHERE user_id = $1
FOR UPDATE;

-- name: InsertRankingRow :one
INSERT INTO rankings (
    club_id, season, player_id, position, previous_position,
    points, rating, singles_points, doubles_points, category, calculated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
)
RETURNING *;

-- name: LatestRankingCalculatedAt :one
SELECT calculated_at
FROM rankings
WHERE club_id = $1 AND rankings.season = $2
ORDER BY calculated_at DESC
LIMIT 1;

-- name: ListLatestRankings :many
SELECT r.id, r.club_id, r.season, r.player_id, r.position, r.previous_position,
       r.points, r.rating, r.singles_points, r.doubles_points, r.category, r.calculated_at,
       u.first_name, u.last_name, p.slug, p.level, p.player_status, p.avatar_url
FROM rankings r
JOIN users u ON u.id = r.player_id
JOIN profiles p ON p.user_id = r.player_id AND p.club_id = r.club_id
WHERE r.club_id = $1
  AND r.season = $2
  AND p.player_status = 'active'
  AND r.calculated_at = (
      SELECT r2.calculated_at FROM rankings r2
      WHERE r2.club_id = $1 AND r2.season = $2
      ORDER BY r2.calculated_at DESC LIMIT 1
  )
  AND (sqlc.narg(category)::text IS NULL OR r.category = sqlc.narg(category))
ORDER BY r.position ASC;

-- name: ListPreviousPositions :many
SELECT rankings.player_id, rankings.position
FROM rankings
WHERE rankings.club_id = $1
  AND rankings.season = $2
  AND rankings.calculated_at = (
      SELECT r2.calculated_at FROM rankings r2
      WHERE r2.club_id = $1
        AND r2.season = $2
        AND r2.calculated_at < $3
      ORDER BY r2.calculated_at DESC
      LIMIT 1
  );

-- name: CountMainDrawWins :one
-- Primary draw: main + playoff + grand_final (not group / lower / third_place).
SELECT COUNT(*)::int AS wins
FROM matches m
JOIN match_sides ms ON ms.match_id = m.id
WHERE m.tournament_id = $1
  AND m.stage IN ('main', 'playoff', 'grand_final')
  AND m.status IN ('completed', 'walkover', 'disqualified')
  AND m.is_bye = false
  AND ms.side = m.winner_side
  AND (ms.player_id = $2 OR ms.partner_id = $2);

-- name: GetPlayerTournamentWinStats :one
SELECT
    COUNT(*) FILTER (
        WHERE m.stage IN ('main', 'playoff', 'grand_final')
          AND m.status IN ('completed', 'walkover', 'disqualified')
          AND ms.side = m.winner_side
    )::int AS primary_wins,
    COUNT(*) FILTER (
        WHERE m.stage IN ('main', 'playoff', 'grand_final')
          AND m.status = 'walkover'
          AND ms.side = m.winner_side
    )::int AS primary_walkover_wins,
    COUNT(*) FILTER (
        WHERE m.stage IN ('lower', 'consolation')
          AND m.status IN ('completed', 'walkover', 'disqualified')
          AND ms.side = m.winner_side
    )::int AS consolation_wins,
    COUNT(*) FILTER (
        WHERE m.stage IN ('lower', 'consolation')
          AND m.status = 'walkover'
          AND ms.side = m.winner_side
    )::int AS consolation_walkover_wins,
    EXISTS (
        SELECT 1
        FROM matches dm
        JOIN match_sides dms ON dms.match_id = dm.id
        WHERE dm.tournament_id = sqlc.arg(tournament_id)
          AND dm.status = 'disqualified'
          AND dm.is_bye = false
          AND dm.winner_side IS NOT NULL
          AND dms.side <> dm.winner_side
          AND (dms.player_id = sqlc.arg(player_id) OR dms.partner_id = sqlc.arg(player_id))
    ) AS disqualified
FROM matches m
JOIN match_sides ms ON ms.match_id = m.id
WHERE m.tournament_id = sqlc.arg(tournament_id)
  AND m.is_bye = false
  AND (ms.player_id = sqlc.arg(player_id) OR ms.partner_id = sqlc.arg(player_id));

-- name: GetPlayerTeamTieWins :one
SELECT COUNT(*)::int AS wins
FROM team_members tm
JOIN team_ties t
  ON t.tournament_id = tm.tournament_id
 AND (t.home_team_id = tm.team_id OR t.away_team_id = tm.team_id)
WHERE tm.tournament_id = $1
  AND tm.player_id = $2
  AND t.status = 'completed'
  AND t.winner_team_id = tm.team_id;

-- Players who appear on a completed/walkover/DQ rubber or match in this tournament.
-- name: ListTeamPlayerIDsWithPlayedMatches :many
SELECT DISTINCT tm.player_id
FROM team_members tm
JOIN match_sides ms ON ms.player_id = tm.player_id OR ms.partner_id = tm.player_id
JOIN matches m ON m.id = ms.match_id AND m.tournament_id = tm.tournament_id
WHERE tm.tournament_id = $1
  AND m.is_bye = false
  AND m.status IN ('completed', 'walkover', 'disqualified');

-- name: CountConfirmedParticipants :one
SELECT COUNT(*)::int AS count
FROM registrations
WHERE tournament_id = $1 AND status = 'confirmed';

-- name: ListConfirmedPlayerIDs :many
SELECT DISTINCT pid AS player_id
FROM (
    SELECT r.player_id AS pid
    FROM registrations r
    WHERE r.tournament_id = $1 AND r.status = 'confirmed'
    UNION ALL
    SELECT r.partner_id AS pid
    FROM registrations r
    WHERE r.tournament_id = $1
      AND r.status = 'confirmed'
      AND r.partner_id IS NOT NULL
) AS players;
