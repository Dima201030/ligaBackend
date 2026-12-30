-- +goose Up
-- +goose StatementBegin
-- Optional public profile notes a player may edit about themselves.
ALTER TABLE profiles
    ADD COLUMN IF NOT EXISTS favorite_club TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS playing_style TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE profiles
    DROP COLUMN IF EXISTS playing_style,
    DROP COLUMN IF EXISTS favorite_club;
-- +goose StatementEnd
