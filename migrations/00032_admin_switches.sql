-- +goose Up
-- +goose StatementBegin
-- Owner switches for admin tabs and individual records.
-- A missing row means the item stays on. Turning a switch off never deletes the record.
CREATE TABLE admin_switches (
    kind        TEXT NOT NULL,
    item_key    TEXT NOT NULL,
    enabled     BOOLEAN NOT NULL DEFAULT true,
    label       TEXT NOT NULL DEFAULT '',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  UUID REFERENCES users (id) ON DELETE SET NULL,
    PRIMARY KEY (kind, item_key),
    CONSTRAINT admin_switches_kind_chk CHECK (kind <> ''),
    CONSTRAINT admin_switches_key_chk CHECK (item_key <> '')
);

CREATE INDEX admin_switches_off_idx ON admin_switches (kind, item_key) WHERE enabled = false;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS admin_switches_off_idx;
DROP TABLE IF EXISTS admin_switches;
-- +goose StatementEnd
