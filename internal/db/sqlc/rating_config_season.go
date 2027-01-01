package sqlc

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
)

const getRatingConfigForSeasonOrEarlier = `-- name: GetRatingConfigForSeasonOrEarlier :one
SELECT id, club_id, season, version, coefficients, active_from, created_by, created_at
FROM rating_configs
WHERE club_id = $1 AND season <= $2
ORDER BY season DESC, version DESC
LIMIT 1
`

type GetRatingConfigForSeasonOrEarlierParams struct {
	ClubID pgtype.UUID
	Season int32
}

// GetRatingConfigForSeasonOrEarlier returns the requested season config, or the
// latest earlier season when the new year has no row yet. Historical rows stay unchanged.
func (q *Queries) GetRatingConfigForSeasonOrEarlier(ctx context.Context, arg GetRatingConfigForSeasonOrEarlierParams) (RatingConfig, error) {
	row := q.db.QueryRow(ctx, getRatingConfigForSeasonOrEarlier, arg.ClubID, arg.Season)
	var i RatingConfig
	err := row.Scan(
		&i.ID,
		&i.ClubID,
		&i.Season,
		&i.Version,
		&i.Coefficients,
		&i.ActiveFrom,
		&i.CreatedBy,
		&i.CreatedAt,
	)
	return i, err
}
