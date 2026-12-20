-- +goose Up
-- +goose StatementBegin
-- Organizer can pin a playoff slot. Auto-advance and group qualifiers skip pinned slots.
-- Existing matches, scores, and players stay unchanged.
ALTER TABLE match_sides
    ADD COLUMN IF NOT EXISTS manual BOOLEAN NOT NULL DEFAULT false;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE match_sides DROP COLUMN IF EXISTS manual;
-- +goose StatementEnd
