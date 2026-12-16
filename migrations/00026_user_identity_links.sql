-- +goose Up
-- +goose StatementBegin
-- MP-182: link legacy providers (Firebase UID) to Postgres users; email-first merge.
CREATE TABLE user_identity_links (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider        TEXT NOT NULL,
    provider_uid    TEXT NOT NULL,
    email_at_link   TEXT,
    linked_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT user_identity_links_provider_chk CHECK (
        provider ~ '^[a-z][a-z0-9_]{1,31}$'
    ),
    CONSTRAINT user_identity_links_provider_uid_chk CHECK (
        char_length(trim(provider_uid)) BETWEEN 1 AND 128
    ),
    CONSTRAINT user_identity_links_email_lower_chk CHECK (
        email_at_link IS NULL OR email_at_link = lower(email_at_link)
    ),
    CONSTRAINT user_identity_links_provider_uid_uidx UNIQUE (provider, provider_uid),
    CONSTRAINT user_identity_links_user_provider_uidx UNIQUE (user_id, provider)
);

CREATE INDEX user_identity_links_user_id_idx ON user_identity_links (user_id);
CREATE INDEX user_identity_links_email_idx ON user_identity_links (email_at_link)
    WHERE email_at_link IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS user_identity_links;
-- +goose StatementEnd
