package sqlc

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
)

const getMatchSideManual = `-- name: GetMatchSideManual :one
SELECT manual
FROM match_sides
WHERE match_id = $1 AND side = $2
`

type GetMatchSideManualParams struct {
	MatchID pgtype.UUID
	Side    int16
}

func (q *Queries) GetMatchSideManual(ctx context.Context, arg GetMatchSideManualParams) (bool, error) {
	row := q.db.QueryRow(ctx, getMatchSideManual, arg.MatchID, arg.Side)
	var manual bool
	err := row.Scan(&manual)
	return manual, err
}

const setMatchSideManual = `-- name: SetMatchSideManual :exec
UPDATE match_sides
SET manual = $3
WHERE match_id = $1 AND side = $2
`

type SetMatchSideManualParams struct {
	MatchID pgtype.UUID
	Side    int16
	Manual  bool
}

func (q *Queries) SetMatchSideManual(ctx context.Context, arg SetMatchSideManualParams) error {
	_, err := q.db.Exec(ctx, setMatchSideManual, arg.MatchID, arg.Side, arg.Manual)
	return err
}

const touchOpenMatch = `-- name: TouchOpenMatch :exec
UPDATE matches
SET version = version + 1,
    updated_at = now()
WHERE id = $1
  AND status IN ('scheduled', 'live', 'bye')
`

func (q *Queries) TouchOpenMatch(ctx context.Context, id pgtype.UUID) error {
	_, err := q.db.Exec(ctx, touchOpenMatch, id)
	return err
}

const reopenByeMatch = `-- name: ReopenByeMatch :exec
UPDATE matches
SET status = 'scheduled',
    is_bye = false,
    winner_side = NULL,
    version = version + 1,
    updated_at = now()
WHERE id = $1
  AND status = 'bye'
  AND score_text IS NULL
  AND score_sets IS NULL
`

func (q *Queries) ReopenByeMatch(ctx context.Context, id pgtype.UUID) error {
	_, err := q.db.Exec(ctx, reopenByeMatch, id)
	return err
}

const getConfirmedRegistrationByPlayer = `-- name: GetConfirmedRegistrationByPlayer :one
SELECT id, tournament_id, player_id, partner_id, looking_for_partner, status, seed, waitlist_position, created_at, confirmed_at, cancelled_at
FROM registrations
WHERE tournament_id = $1
  AND status = 'confirmed'
  AND (player_id = $2 OR partner_id = $2)
LIMIT 1
`

type GetConfirmedRegistrationByPlayerParams struct {
	TournamentID pgtype.UUID
	PlayerID     pgtype.UUID
}

func (q *Queries) GetConfirmedRegistrationByPlayer(ctx context.Context, arg GetConfirmedRegistrationByPlayerParams) (Registration, error) {
	row := q.db.QueryRow(ctx, getConfirmedRegistrationByPlayer, arg.TournamentID, arg.PlayerID)
	var i Registration
	err := row.Scan(
		&i.ID,
		&i.TournamentID,
		&i.PlayerID,
		&i.PartnerID,
		&i.LookingForPartner,
		&i.Status,
		&i.Seed,
		&i.WaitlistPosition,
		&i.CreatedAt,
		&i.ConfirmedAt,
		&i.CancelledAt,
	)
	return i, err
}
