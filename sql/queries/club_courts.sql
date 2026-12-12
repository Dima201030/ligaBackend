-- name: ListClubCourts :many
SELECT * FROM club_courts
WHERE club_id = $1
ORDER BY sort_order ASC, name ASC;

-- name: GetClubCourtByID :one
SELECT * FROM club_courts
WHERE id = $1 AND club_id = $2;

-- name: CreateClubCourt :one
INSERT INTO club_courts (club_id, name, surface, sort_order)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: UpdateClubCourt :one
UPDATE club_courts
SET name = $3,
    surface = $4,
    sort_order = $5,
    updated_at = now()
WHERE id = $1 AND club_id = $2
RETURNING *;

-- name: DeleteClubCourt :exec
DELETE FROM club_courts
WHERE id = $1 AND club_id = $2;

-- name: CountClubCourts :one
SELECT COUNT(*)::int AS count
FROM club_courts
WHERE club_id = $1;
