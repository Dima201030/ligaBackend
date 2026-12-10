-- +goose Up
-- +goose StatementBegin
CREATE TABLE news_post_images (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    club_id       UUID NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    post_id       UUID NOT NULL REFERENCES news_posts (id) ON DELETE CASCADE,
    file_id       UUID REFERENCES files (id) ON DELETE SET NULL,
    url           TEXT NOT NULL,
    sort_order    INT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX news_post_images_post_idx
    ON news_post_images (post_id, sort_order, created_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE news_post_images;
-- +goose StatementEnd
