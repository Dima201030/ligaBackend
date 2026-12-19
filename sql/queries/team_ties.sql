-- name: CreateTeamTie :one
INSERT INTO team_ties (
    club_id, tournament_id, bracket_key, stage, round_index, position,
    round_label, home_team_id, away_team_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: LinkTeamTieNext :exec
UPDATE team_ties SET
    next_tie_id = (SELECT t.id FROM team_ties t WHERE t.tournament_id = $1 AND t.bracket_key = $2),
    next_slot = $3,
    updated_at = now()
WHERE team_ties.tournament_id = $1 AND team_ties.bracket_key = $4;

-- name: LinkTeamTieLoserNext :exec
UPDATE team_ties SET
    loser_next_tie_id = (SELECT t.id FROM team_ties t WHERE t.tournament_id = $1 AND t.bracket_key = $2),
    loser_next_slot = $3,
    updated_at = now()
WHERE team_ties.tournament_id = $1 AND team_ties.bracket_key = $4;

-- name: ListTeamTiesByTournament :many
SELECT * FROM team_ties
WHERE club_id = $1 AND tournament_id = $2
ORDER BY stage, round_index, position;

-- name: GetTeamTieByID :one
SELECT * FROM team_ties WHERE id = $1;

-- name: GetTeamTieByClubAndID :one
SELECT * FROM team_ties WHERE club_id = $1 AND id = $2;

-- name: UpdateTeamTieSchedule :one
UPDATE team_ties SET
    scheduled_at = $3,
    court = $4,
    version = version + 1,
    updated_at = now()
WHERE club_id = $1 AND id = $2 AND version = $5
RETURNING *;

-- name: UpdateTeamTieProgress :exec
UPDATE team_ties SET
    home_points = $2,
    away_points = $3,
    winner_team_id = $4,
    status = $5,
    version = version + 1,
    updated_at = now()
WHERE id = $1;

-- name: ResetTeamTiePlay :exec
UPDATE team_ties SET
    home_points = 0,
    away_points = 0,
    winner_team_id = NULL,
    status = 'scheduled',
    home_lineup_at = NULL,
    away_lineup_at = NULL,
    version = version + 1,
    updated_at = now()
WHERE id = $1;

-- name: SetTeamTieHomeTeam :exec
UPDATE team_ties SET home_team_id = $2, updated_at = now()
WHERE id = $1;

-- name: SetTeamTieAwayTeam :exec
UPDATE team_ties SET away_team_id = $2, updated_at = now()
WHERE id = $1;

-- name: PublishTeamTieHomeLineup :one
UPDATE team_ties SET home_lineup_at = now(), updated_at = now()
WHERE club_id = $1 AND id = $2
RETURNING *;

-- name: PublishTeamTieAwayLineup :one
UPDATE team_ties SET away_lineup_at = now(), updated_at = now()
WHERE club_id = $1 AND id = $2
RETURNING *;

-- name: DeleteTeamTiesByTournament :exec
DELETE FROM team_ties WHERE club_id = $1 AND tournament_id = $2;

-- name: CountTeamTiesByTournament :one
SELECT COUNT(*)::int AS count
FROM team_ties
WHERE club_id = $1 AND tournament_id = $2;

-- name: CountOpenTeamTiesByTournament :one
SELECT COUNT(*)::int AS count
FROM team_ties
WHERE tournament_id = $1 AND status NOT IN ('completed', 'cancelled', 'walkover');

-- name: DeleteTeamRubberMatches :exec
DELETE FROM matches
WHERE tournament_id = $1 AND stage = 'team';

-- name: CreateTeamRubber :one
INSERT INTO team_tie_rubbers (club_id, team_tie_id, position, kind, match_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: UpdateTeamRubberHomePlayers :exec
UPDATE team_tie_rubbers SET
    home_player_id = $2,
    home_partner_id = $3,
    updated_at = now()
WHERE id = $1;

-- name: UpdateTeamRubberAwayPlayers :exec
UPDATE team_tie_rubbers SET
    away_player_id = $2,
    away_partner_id = $3,
    updated_at = now()
WHERE id = $1;

-- name: ListTeamRubbersByTie :many
SELECT
    r.*,
    m.status AS match_status,
    m.winner_side AS match_winner_side,
    m.score_sets AS match_score_sets,
    m.score_text AS match_score_text,
    m.scheduled_at AS match_scheduled_at,
    m.court AS match_court
FROM team_tie_rubbers r
LEFT JOIN matches m ON m.id = r.match_id
WHERE r.team_tie_id = $1
ORDER BY r.position;

-- name: GetTeamRubberByMatchID :one
SELECT * FROM team_tie_rubbers WHERE match_id = $1;

-- name: WalkoverTeamTieRubbers :exec
UPDATE matches SET
    status = 'walkover',
    winner_side = $2,
    score_text = 'тех. победа',
    score_sets = 'null',
    version = version + 1,
    updated_at = now()
WHERE id IN (
    SELECT match_id FROM team_tie_rubbers
    WHERE team_tie_id = $1 AND match_id IS NOT NULL
)
AND status IN ('scheduled', 'live');

-- name: ListTeamRubberPlayersByTournament :many
SELECT
    r.team_tie_id,
    r.position,
    r.kind,
    r.home_player_id,
    r.home_partner_id,
    r.away_player_id,
    r.away_partner_id
FROM team_tie_rubbers r
JOIN team_ties t ON t.id = r.team_tie_id
WHERE t.club_id = $1 AND t.tournament_id = $2
ORDER BY r.team_tie_id, r.position;

-- name: CountTeamRubberAssignmentsForPlayer :one
SELECT count(*)::int AS count
FROM team_tie_rubbers r
JOIN team_ties t ON t.id = r.team_tie_id
WHERE t.club_id = $1
  AND t.tournament_id = $2
  AND (
    r.home_player_id = sqlc.arg(player_id)
    OR r.home_partner_id = sqlc.arg(player_id)
    OR r.away_player_id = sqlc.arg(player_id)
    OR r.away_partner_id = sqlc.arg(player_id)
  );
