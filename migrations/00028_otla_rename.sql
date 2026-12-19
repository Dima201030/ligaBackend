-- +goose Up
-- +goose StatementBegin
-- MP-218: stored league/platform copy Pairly → OTLA. Clubs, tournaments, matches, scores, and rosters stay unchanged.
UPDATE pages
SET
    title = replace(title, 'Pairly', 'OTLA'),
    body_markdown = replace(body_markdown, 'Pairly', 'OTLA'),
    updated_at = now()
WHERE title LIKE '%Pairly%'
   OR body_markdown LIKE '%Pairly%';

UPDATE news_posts
SET
    tag = 'OTLA',
    updated_at = now()
WHERE tag = 'Pairly';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE pages
SET
    title = replace(title, 'OTLA', 'Pairly'),
    body_markdown = replace(body_markdown, 'OTLA', 'Pairly'),
    updated_at = now()
WHERE title LIKE '%OTLA%'
   OR body_markdown LIKE '%OTLA%';

UPDATE news_posts
SET
    tag = 'Pairly',
    updated_at = now()
WHERE tag = 'OTLA';
-- +goose StatementEnd
