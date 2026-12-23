-- +goose Up
-- +goose StatementBegin
-- Per-user capability toggles. Existing roles stay stored for compatibility,
-- but after this backfill access is decided by capabilities_ready + capabilities.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS capabilities TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS capabilities_ready BOOLEAN NOT NULL DEFAULT false;

-- Tournament desk shared by platform organizers, club organizers, admins, superadmins.
-- Platform organizer / admin / superadmin: tournaments in any club.
UPDATE users
SET capabilities = ARRAY[
    'tournaments','scores','brackets','registrations','teams','players',
    'identity','files','ratings','any_club'
]::text[]
WHERE role = 'organizer';

UPDATE users
SET capabilities = ARRAY[
    'tournaments','scores','brackets','registrations','teams','players',
    'identity','files','ratings','any_club',
    'club_settings','club_content','audit',
    'club_members','applications','create_club'
]::text[]
WHERE role = 'owner';

UPDATE users
SET capabilities = ARRAY[
    'tournaments','scores','brackets','registrations','teams','players',
    'identity','files','ratings','any_club',
    'club_settings','club_content','audit',
    'club_members','applications','create_club',
    'analytics','wipe','secrets'
]::text[]
WHERE role = 'superadmin';

-- Club organizer membership: club desk + content, scoped to memberships.
UPDATE users u
SET capabilities = ARRAY(
    SELECT DISTINCT cap
    FROM unnest(
        u.capabilities || ARRAY[
            'tournaments','scores','brackets','registrations','teams','players',
            'identity','files','ratings',
            'club_settings','club_content','audit'
        ]::text[]
    ) AS cap
)
WHERE EXISTS (
    SELECT 1 FROM club_memberships m
    WHERE m.user_id = u.id
      AND m.status = 'active'
      AND m.role = 'organizer'
);

-- Club owner membership: people admin inside that club.
UPDATE users u
SET capabilities = ARRAY(
    SELECT DISTINCT cap
    FROM unnest(
        u.capabilities || ARRAY[
            'tournaments','scores','brackets','registrations','teams','players',
            'identity','files','ratings',
            'club_settings','club_content','audit',
            'club_members','applications','create_club'
        ]::text[]
    ) AS cap
)
WHERE EXISTS (
    SELECT 1 FROM club_memberships m
    WHERE m.user_id = u.id
      AND m.status = 'active'
      AND m.role = 'owner'
);

-- lil (capability editor): keep full access so the editor account is never locked out.
UPDATE users
SET capabilities = ARRAY[
    'tournaments','scores','brackets','registrations','teams','players',
    'identity','files','ratings','any_club',
    'club_settings','club_content','audit',
    'club_members','applications','create_club',
    'analytics','wipe','secrets'
]::text[]
WHERE email IS NOT NULL AND lower(email) = 'dima@kojem.ru';

UPDATE users SET capabilities_ready = true;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE users DROP COLUMN IF EXISTS capabilities_ready;
ALTER TABLE users DROP COLUMN IF EXISTS capabilities;
-- +goose StatementEnd
