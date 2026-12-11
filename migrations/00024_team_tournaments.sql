-- +goose Up
-- +goose StatementBegin
ALTER TABLE tournaments
    ADD COLUMN team_config JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE TABLE teams (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    club_id         UUID NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    tournament_id   UUID NOT NULL REFERENCES tournaments (id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    seed            INT,
    captain_id      UUID REFERENCES users (id) ON DELETE SET NULL,
    status          TEXT NOT NULL DEFAULT 'active',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT teams_tournament_name_uidx UNIQUE (tournament_id, name),
    CONSTRAINT teams_name_chk CHECK (char_length(trim(name)) BETWEEN 1 AND 80),
    CONSTRAINT teams_seed_chk CHECK (seed IS NULL OR seed >= 1),
    CONSTRAINT teams_status_chk CHECK (status IN ('active', 'withdrawn'))
);

CREATE INDEX teams_tournament_id_idx ON teams (tournament_id);
CREATE INDEX teams_club_id_idx ON teams (club_id);

CREATE TABLE team_members (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    club_id         UUID NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    tournament_id   UUID NOT NULL REFERENCES tournaments (id) ON DELETE CASCADE,
    team_id         UUID NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    player_id       UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role            TEXT NOT NULL DEFAULT 'main',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT team_members_team_player_uidx UNIQUE (team_id, player_id),
    CONSTRAINT team_members_tournament_player_uidx UNIQUE (tournament_id, player_id),
    CONSTRAINT team_members_role_chk CHECK (role IN ('main', 'reserve'))
);

CREATE INDEX team_members_team_id_idx ON team_members (team_id);
CREATE INDEX team_members_player_id_idx ON team_members (player_id);

CREATE TABLE team_ties (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    club_id             UUID NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    tournament_id       UUID NOT NULL REFERENCES tournaments (id) ON DELETE CASCADE,
    bracket_key         TEXT NOT NULL,
    stage               TEXT NOT NULL DEFAULT 'main',
    round_index         INT NOT NULL DEFAULT 0,
    position            INT NOT NULL DEFAULT 0,
    round_label         TEXT NOT NULL DEFAULT '',
    home_team_id        UUID REFERENCES teams (id) ON DELETE SET NULL,
    away_team_id        UUID REFERENCES teams (id) ON DELETE SET NULL,
    status              match_status NOT NULL DEFAULT 'scheduled',
    scheduled_at        TIMESTAMPTZ,
    court               TEXT,
    home_points         INT NOT NULL DEFAULT 0,
    away_points         INT NOT NULL DEFAULT 0,
    winner_team_id      UUID REFERENCES teams (id) ON DELETE SET NULL,
    next_tie_id         UUID REFERENCES team_ties (id) ON DELETE SET NULL,
    next_slot           SMALLINT,
    loser_next_tie_id   UUID REFERENCES team_ties (id) ON DELETE SET NULL,
    loser_next_slot     SMALLINT,
    home_lineup_at      TIMESTAMPTZ,
    away_lineup_at      TIMESTAMPTZ,
    version             INT NOT NULL DEFAULT 1,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT team_ties_tournament_key_uidx UNIQUE (tournament_id, bracket_key),
    CONSTRAINT team_ties_next_slot_chk CHECK (next_slot IS NULL OR next_slot IN (1, 2)),
    CONSTRAINT team_ties_loser_slot_chk CHECK (loser_next_slot IS NULL OR loser_next_slot IN (1, 2)),
    CONSTRAINT team_ties_points_chk CHECK (home_points >= 0 AND away_points >= 0),
    CONSTRAINT team_ties_version_chk CHECK (version >= 1)
);

CREATE INDEX team_ties_tournament_id_idx ON team_ties (tournament_id);
CREATE INDEX team_ties_tournament_status_idx ON team_ties (tournament_id, status);
CREATE INDEX team_ties_next_tie_id_idx ON team_ties (next_tie_id);
CREATE INDEX team_ties_scheduled_at_idx ON team_ties (scheduled_at);

CREATE TABLE team_tie_rubbers (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    club_id             UUID NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    team_tie_id         UUID NOT NULL REFERENCES team_ties (id) ON DELETE CASCADE,
    position            INT NOT NULL,
    kind                TEXT NOT NULL,
    match_id            UUID REFERENCES matches (id) ON DELETE SET NULL,
    home_player_id      UUID REFERENCES users (id) ON DELETE SET NULL,
    home_partner_id     UUID REFERENCES users (id) ON DELETE SET NULL,
    away_player_id      UUID REFERENCES users (id) ON DELETE SET NULL,
    away_partner_id     UUID REFERENCES users (id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT team_tie_rubbers_tie_position_uidx UNIQUE (team_tie_id, position),
    CONSTRAINT team_tie_rubbers_kind_chk CHECK (kind IN ('singles', 'doubles')),
    CONSTRAINT team_tie_rubbers_position_chk CHECK (position >= 1)
);

CREATE INDEX team_tie_rubbers_tie_id_idx ON team_tie_rubbers (team_tie_id);
CREATE INDEX team_tie_rubbers_match_id_idx ON team_tie_rubbers (match_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS team_tie_rubbers;
DROP TABLE IF EXISTS team_ties;
DROP TABLE IF EXISTS team_members;
DROP TABLE IF EXISTS teams;
ALTER TABLE tournaments DROP COLUMN IF EXISTS team_config;
-- +goose StatementEnd
