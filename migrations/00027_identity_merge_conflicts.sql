-- +goose Up
-- +goose StatementBegin
-- MP-188: manual queue for ambiguous ФИО / phone-hint identity merges (no phone automerge).
CREATE TABLE identity_merge_conflicts (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    status               TEXT NOT NULL DEFAULT 'open',
    reason               TEXT NOT NULL,
    email                TEXT,
    provider             TEXT NOT NULL,
    provider_uid         TEXT NOT NULL,
    proposed_first_name  TEXT NOT NULL DEFAULT '',
    proposed_last_name   TEXT NOT NULL DEFAULT '',
    proposed_phone       TEXT,
    candidate_user_id    UUID REFERENCES users (id) ON DELETE SET NULL,
    note                 TEXT NOT NULL DEFAULT '',
    created_by           UUID REFERENCES users (id) ON DELETE SET NULL,
    resolved_by          UUID REFERENCES users (id) ON DELETE SET NULL,
    resolved_at          TIMESTAMPTZ,
    resolution_note      TEXT NOT NULL DEFAULT '',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT identity_merge_conflicts_status_chk CHECK (
        status IN ('open', 'linked', 'dismissed')
    ),
    CONSTRAINT identity_merge_conflicts_reason_chk CHECK (
        reason IN ('fio_mismatch', 'phone_hint', 'ambiguous_email', 'manual')
    ),
    CONSTRAINT identity_merge_conflicts_provider_chk CHECK (
        provider ~ '^[a-z][a-z0-9_]{1,31}$'
    ),
    CONSTRAINT identity_merge_conflicts_provider_uid_chk CHECK (
        char_length(trim(provider_uid)) BETWEEN 1 AND 128
    ),
    CONSTRAINT identity_merge_conflicts_email_lower_chk CHECK (
        email IS NULL OR email = lower(email)
    )
);

CREATE UNIQUE INDEX identity_merge_conflicts_open_provider_uidx
    ON identity_merge_conflicts (provider, provider_uid)
    WHERE status = 'open';

CREATE INDEX identity_merge_conflicts_status_idx
    ON identity_merge_conflicts (status, created_at DESC);

CREATE INDEX identity_merge_conflicts_email_idx
    ON identity_merge_conflicts (email)
    WHERE email IS NOT NULL;

CREATE INDEX identity_merge_conflicts_candidate_idx
    ON identity_merge_conflicts (candidate_user_id)
    WHERE candidate_user_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS identity_merge_conflicts;
-- +goose StatementEnd
