-- +goose Up
-- +goose StatementBegin
CREATE TABLE club_courts (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    club_id     UUID NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    surface     surface_type NOT NULL DEFAULT 'hard',
    sort_order  INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT club_courts_club_name_uidx UNIQUE (club_id, name),
    CONSTRAINT club_courts_name_chk CHECK (char_length(trim(name)) BETWEEN 1 AND 80),
    CONSTRAINT club_courts_sort_chk CHECK (sort_order >= 0 AND sort_order <= 1000)
);

CREATE INDEX club_courts_club_sort_idx ON club_courts (club_id, sort_order ASC, name ASC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS club_courts;
-- +goose StatementEnd
