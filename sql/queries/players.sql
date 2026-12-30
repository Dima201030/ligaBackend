-- name: CreateProfile :one
INSERT INTO profiles (
    user_id, club_id, phone, level, slug, gender, city, bio, avatar_url,
    player_status, rating, points, singles_points, doubles_points, matches_played, wins, losses
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9,
    $10, $11, $12, $13, $14, $15, $16, $17
)
RETURNING *;

-- name: CreateApprovedProfile :one
-- Organizer placeholder: start already verification-approved for tournament gate.
INSERT INTO profiles (
    user_id, club_id, phone, level, slug, gender, city, bio, avatar_url,
    player_status, verification_status, verified_at, verified_by, verification_note,
    rating, points, singles_points, doubles_points, matches_played, wins, losses
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9,
    $10, 'approved', now(), $11, $12,
    $13, $14, $15, $16, $17, $18, $19
)
RETURNING *;

-- name: GetProfileByUserID :one
SELECT user_id, club_id, phone, level, slug, gender, city, bio, favorite_club, playing_style, avatar_url, avatar_file_id, player_status,
       birth_date, verification_status, verified_at, verified_by, verification_note,
       rating, points, singles_points, doubles_points, matches_played, wins, losses,
       notification_prefs, created_at, updated_at
FROM profiles
WHERE user_id = $1;

-- name: GetProfileBySlug :one
SELECT user_id, club_id, phone, level, slug, gender, city, bio, favorite_club, playing_style, avatar_url, avatar_file_id, player_status,
       birth_date, verification_status, verified_at, verified_by, verification_note,
       rating, points, singles_points, doubles_points, matches_played, wins, losses,
       notification_prefs, created_at, updated_at
FROM profiles
WHERE club_id = $1 AND slug = $2;

-- name: ConfirmProfileVerification :one
UPDATE profiles
SET phone = COALESCE(sqlc.narg(phone), phone),
    level = COALESCE(sqlc.narg(level), level),
    birth_date = COALESCE(sqlc.narg(birth_date), birth_date),
    verification_status = sqlc.arg(verification_status),
    verified_at = CASE
        WHEN sqlc.arg(verification_status)::profile_verification_status = 'approved' THEN now()
        ELSE NULL::timestamptz
    END,
    -- Cast THEN/ELSE to uuid: bare NULL makes Postgres type the CASE as text,
    -- which fails assigning to verified_by (uuid) under pgx prepared statements.
    verified_by = CASE
        WHEN sqlc.arg(verification_status)::profile_verification_status = 'approved' THEN sqlc.arg(verified_by)::uuid
        ELSE NULL::uuid
    END,
    verification_note = COALESCE(sqlc.narg(verification_note), verification_note),
    updated_at = now()
WHERE user_id = sqlc.arg(user_id)
RETURNING *;

-- name: MergeProfileFromSource :one
-- Keep placeholder non-empty fields; fill blanks from source application profile.
UPDATE profiles AS dst
SET phone = COALESCE(NULLIF(dst.phone, ''), src.phone),
    level = CASE
        WHEN dst.level IS NULL OR dst.level = '' THEN src.level
        ELSE dst.level
    END,
    birth_date = COALESCE(dst.birth_date, src.birth_date),
    gender = CASE
        WHEN dst.gender IS NULL OR dst.gender = '' THEN src.gender
        ELSE dst.gender
    END,
    city = CASE
        WHEN dst.city IS NULL OR dst.city = '' THEN src.city
        ELSE dst.city
    END,
    bio = CASE
        WHEN dst.bio IS NULL OR dst.bio = '' THEN src.bio
        ELSE dst.bio
    END,
    favorite_club = CASE
        WHEN dst.favorite_club IS NULL OR dst.favorite_club = '' THEN src.favorite_club
        ELSE dst.favorite_club
    END,
    playing_style = CASE
        WHEN dst.playing_style IS NULL OR dst.playing_style = '' THEN src.playing_style
        ELSE dst.playing_style
    END,
    avatar_url = COALESCE(dst.avatar_url, src.avatar_url),
    updated_at = now()
FROM profiles AS src
WHERE dst.user_id = sqlc.arg(dst_user_id)
  AND src.user_id = sqlc.arg(src_user_id)
RETURNING dst.*;

-- name: UpdateProfileLevelAndNames :exec
UPDATE profiles
SET level = $2, updated_at = now()
WHERE user_id = $1;

-- name: UpdateProfilePublic :one
UPDATE profiles
SET gender = COALESCE(sqlc.narg(gender), gender),
    city = COALESCE(sqlc.narg(city), city),
    bio = COALESCE(sqlc.narg(bio), bio),
    avatar_url = COALESCE(sqlc.narg(avatar_url), avatar_url),
    player_status = COALESCE(sqlc.narg(player_status), player_status),
    level = COALESCE(sqlc.narg(level), level),
    birth_date = COALESCE(sqlc.narg(birth_date), birth_date),
    updated_at = now()
WHERE user_id = sqlc.arg(user_id)
RETURNING *;

-- name: UpdateMyProfile :one
UPDATE profiles
SET phone = $2,
    city = $3,
    bio = $4,
    level = $5,
    gender = $6,
    updated_at = now()
WHERE user_id = $1
RETURNING *;

-- name: UpdateMyPublicProfile :one
-- Player self-serve: optional public notes only. Name, category, email and phone stay organizer-owned.
UPDATE profiles
SET city = COALESCE(sqlc.narg(city), city),
    bio = COALESCE(sqlc.narg(bio), bio),
    favorite_club = COALESCE(sqlc.narg(favorite_club), favorite_club),
    playing_style = COALESCE(sqlc.narg(playing_style), playing_style),
    updated_at = now()
WHERE user_id = sqlc.arg(user_id)
RETURNING *;

-- name: UpdateNotificationPrefs :one
UPDATE profiles
SET notification_prefs = $2,
    updated_at = now()
WHERE user_id = $1
RETURNING user_id, notification_prefs, updated_at;

-- name: AnonymizeProfile :one
UPDATE profiles
SET phone = NULL,
    gender = NULL,
    city = '',
    bio = '',
    favorite_club = '',
    playing_style = '',
    avatar_url = NULL,
    avatar_file_id = NULL,
    birth_date = NULL,
    player_status = 'archived',
    verification_note = COALESCE(verification_note, '') || ' account_erased',
    updated_at = now()
WHERE user_id = $1
RETURNING *;

-- name: SetProfilePlayerStatus :one
-- Club-scoped visibility for public players / live ranking (active|blocked|archived).
UPDATE profiles
SET player_status = $2,
    updated_at = now()
WHERE user_id = $1
RETURNING *;

-- name: ListPublicPlayers :many
SELECT
    u.id,
    u.first_name,
    u.last_name,
    u.status AS user_status,
    p.slug,
    p.level,
    p.gender,
    p.city,
    p.bio,
    p.favorite_club,
    p.playing_style,
    p.avatar_url,
    p.player_status,
    p.rating,
    p.points,
    p.singles_points,
    p.doubles_points,
    p.matches_played,
    p.wins,
    p.losses,
    p.created_at,
    p.updated_at
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.club_id = sqlc.arg(club_id)
  AND u.status = 'approved'
  AND p.player_status = 'active'
  AND (sqlc.narg(category)::text IS NULL OR p.level = sqlc.narg(category))
  AND (
      sqlc.narg(query)::text IS NULL
      OR u.first_name ILIKE '%' || sqlc.narg(query) || '%'
      OR u.last_name ILIKE '%' || sqlc.narg(query) || '%'
      OR p.slug ILIKE '%' || sqlc.narg(query) || '%'
  )
ORDER BY p.points DESC, p.rating DESC, u.last_name ASC, u.first_name ASC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: GetPublicPlayerBySlug :one
SELECT
    u.id,
    u.first_name,
    u.last_name,
    u.status AS user_status,
    p.slug,
    p.level,
    p.gender,
    p.city,
    p.bio,
    p.favorite_club,
    p.playing_style,
    p.avatar_url,
    p.player_status,
    p.rating,
    p.points,
    p.singles_points,
    p.doubles_points,
    p.matches_played,
    p.wins,
    p.losses,
    p.created_at,
    p.updated_at
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.club_id = $1
  AND p.slug = $2
  AND u.status = 'approved'
  AND p.player_status IN ('active', 'archived');

-- name: ListOrganizerPlayers :many
SELECT
    u.id,
    u.email,
    u.first_name,
    u.last_name,
    u.role,
    u.status AS user_status,
    p.slug,
    p.level,
    p.gender,
    p.city,
    p.bio,
    p.favorite_club,
    p.playing_style,
    p.avatar_url,
    p.player_status,
    p.birth_date,
    p.verification_status,
    p.verified_at,
    p.rating,
    p.points,
    p.singles_points,
    p.doubles_points,
    p.matches_played,
    p.wins,
    p.losses,
    p.phone,
    p.created_at,
    p.updated_at
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.club_id = sqlc.arg(club_id)
  AND p.player_status IN ('active', 'blocked')
  AND (sqlc.narg(user_status)::text IS NULL OR u.status = sqlc.narg(user_status)::user_status)
  AND (sqlc.narg(category)::text IS NULL OR p.level = sqlc.narg(category))
ORDER BY u.created_at DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: ListAllOrganizerPlayers :many
-- Platform player desk: every active/blocked profile, not one club.
SELECT
    u.id,
    u.email,
    u.first_name,
    u.last_name,
    u.role,
    u.status AS user_status,
    p.slug,
    p.level,
    p.gender,
    p.city,
    p.bio,
    p.favorite_club,
    p.playing_style,
    p.avatar_url,
    p.player_status,
    p.birth_date,
    p.verification_status,
    p.verified_at,
    p.rating,
    p.points,
    p.singles_points,
    p.doubles_points,
    p.matches_played,
    p.wins,
    p.losses,
    p.phone,
    p.created_at,
    p.updated_at
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.player_status IN ('active', 'blocked')
  AND (sqlc.narg(user_status)::text IS NULL OR u.status = sqlc.narg(user_status)::user_status)
  AND (sqlc.narg(category)::text IS NULL OR p.level = sqlc.narg(category))
ORDER BY u.created_at DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: FindClubPlayerIdentityMatches :many
-- Duplicate guard for placeholder create: same club, FIO and/or phone digits.
-- phone_digits is the last 10 digits (or NULL to skip phone match).
SELECT
    u.id,
    u.email,
    u.first_name,
    u.last_name,
    u.status AS user_status,
    p.slug,
    p.level,
    p.phone,
    p.player_status,
    CASE
        WHEN sqlc.narg(phone_digits)::text IS NOT NULL
            AND NULLIF(regexp_replace(COALESCE(p.phone, ''), '[^0-9]', '', 'g'), '') IS NOT NULL
            AND right(regexp_replace(p.phone, '[^0-9]', '', 'g'), 10) = sqlc.narg(phone_digits)::text
        THEN 'phone'
        ELSE 'name'
    END AS match_by
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.club_id = sqlc.arg(club_id)
  AND u.role = 'player'
  AND u.status IN ('pending', 'approved')
  AND p.player_status IN ('active', 'blocked')
  AND NOT (u.first_name = 'Удалённый' AND u.last_name = 'аккаунт')
  AND (
    (
      lower(trim(u.first_name)) = lower(trim(sqlc.arg(first_name)))
      AND lower(trim(u.last_name)) = lower(trim(sqlc.arg(last_name)))
    )
    OR (
      sqlc.narg(phone_digits)::text IS NOT NULL
      AND NULLIF(regexp_replace(COALESCE(p.phone, ''), '[^0-9]', '', 'g'), '') IS NOT NULL
      AND right(regexp_replace(p.phone, '[^0-9]', '', 'g'), 10) = sqlc.narg(phone_digits)::text
    )
  )
ORDER BY
  CASE
    WHEN sqlc.narg(phone_digits)::text IS NOT NULL
      AND NULLIF(regexp_replace(COALESCE(p.phone, ''), '[^0-9]', '', 'g'), '') IS NOT NULL
      AND right(regexp_replace(p.phone, '[^0-9]', '', 'g'), 10) = sqlc.narg(phone_digits)::text
    THEN 0
    ELSE 1
  END,
  u.created_at ASC
LIMIT 5;
