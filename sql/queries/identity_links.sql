-- name: CreateIdentityLink :one
INSERT INTO user_identity_links (
    user_id, provider, provider_uid, email_at_link
) VALUES (
    $1, $2, $3, $4
)
RETURNING id, user_id, provider, provider_uid, email_at_link, linked_at;

-- name: GetIdentityLinkByProviderUID :one
SELECT id, user_id, provider, provider_uid, email_at_link, linked_at
FROM user_identity_links
WHERE provider = $1 AND provider_uid = $2;

-- name: GetIdentityLinkByUserProvider :one
SELECT id, user_id, provider, provider_uid, email_at_link, linked_at
FROM user_identity_links
WHERE user_id = $1 AND provider = $2;

-- name: ListIdentityLinksByUser :many
SELECT id, user_id, provider, provider_uid, email_at_link, linked_at
FROM user_identity_links
WHERE user_id = $1
ORDER BY linked_at ASC;

-- name: ListIdentityLinksByEmail :many
SELECT id, user_id, provider, provider_uid, email_at_link, linked_at
FROM user_identity_links
WHERE email_at_link = $1
ORDER BY linked_at ASC;

-- name: DeleteIdentityLink :exec
DELETE FROM user_identity_links
WHERE user_id = $1 AND provider = $2;
