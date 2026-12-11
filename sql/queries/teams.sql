-- name: CreateTeam :one
INSERT INTO teams (club_id, tournament_id, name, seed, captain_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetTeamByClubAndID :one
SELECT * FROM teams
WHERE club_id = $1 AND id = $2;

-- name: ListTeamsByTournament :many
SELECT * FROM teams
WHERE club_id = $1 AND tournament_id = $2
ORDER BY seed ASC NULLS LAST, created_at ASC;

-- name: UpdateTeam :one
UPDATE teams SET
    name = $3,
    seed = $4,
    captain_id = $5,
    status = $6,
    updated_at = now()
WHERE club_id = $1 AND id = $2
RETURNING *;

-- name: DeleteTeam :exec
DELETE FROM teams
WHERE club_id = $1 AND id = $2;

-- name: AddTeamMember :one
INSERT INTO team_members (club_id, tournament_id, team_id, player_id, role)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: RemoveTeamMember :exec
DELETE FROM team_members
WHERE club_id = $1 AND team_id = $2 AND player_id = $3;

-- name: ListTeamPlayerIDsByTournament :many
SELECT DISTINCT tm.player_id
FROM team_members tm
WHERE tm.tournament_id = $1;

-- name: ListTeamMembersByTournament :many
SELECT
    tm.team_id,
    tm.player_id,
    tm.role,
    tm.created_at,
    u.first_name,
    u.last_name,
    p.level,
    p.rating,
    p.slug
FROM team_members tm
JOIN users u ON u.id = tm.player_id
JOIN profiles p ON p.user_id = tm.player_id
WHERE tm.club_id = $1 AND tm.tournament_id = $2
ORDER BY tm.team_id, tm.created_at;

-- name: CountTeamsByTournament :one
SELECT COUNT(*)::int AS count
FROM teams
WHERE club_id = $1 AND tournament_id = $2;

-- name: CountTeamMembers :one
SELECT COUNT(*)::int AS count
FROM team_members
WHERE team_id = $1;

-- name: GetTeamByID :one
SELECT * FROM teams
WHERE id = $1;

-- name: CountTeamTiesByTeam :one
SELECT COUNT(*)::int AS count
FROM team_ties
WHERE home_team_id = $1 OR away_team_id = $1;

-- name: GetConfirmedRegistrationPlayer :one
SELECT * FROM registrations
WHERE tournament_id = $1 AND player_id = $2 AND status = 'confirmed';
