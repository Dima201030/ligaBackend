package tournaments

import (
	"context"
	"errors"
	"time"

	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrTournamentNotFound   = errors.New("tournament not found")
	ErrRegistrationClosed   = errors.New("registration closed")
	ErrAlreadyRegistered    = errors.New("already registered")
	ErrPartnerBusy          = errors.New("partner busy")
	ErrSelfPartner          = errors.New("self partner")
	ErrPartnerRequired      = errors.New("partner required")
	ErrPartnerNotFound      = errors.New("partner not found")
	ErrNotRegistered        = errors.New("not registered")
	ErrInvalidPairFlags     = errors.New("invalid pair flags")
	ErrInvalidStatus        = errors.New("invalid registration status")
	ErrCapacityFull         = errors.New("tournament capacity full")
	ErrRegistrationMismatch = errors.New("registration tournament mismatch")
	ErrNotPairTournament    = errors.New("not pair tournament")
	ErrHasPlayedMatches     = errors.New("registration has played matches")
)

func isOccupyingStatus(s sqlc.RegistrationStatus) bool {
	return s == sqlc.RegistrationStatusConfirmed || s == sqlc.RegistrationStatusPending
}

func parseRegistrationStatus(raw string) (sqlc.RegistrationStatus, bool) {
	switch sqlc.RegistrationStatus(raw) {
	case sqlc.RegistrationStatusPending,
		sqlc.RegistrationStatusConfirmed,
		sqlc.RegistrationStatusWaitlist,
		sqlc.RegistrationStatusCancelled,
		sqlc.RegistrationStatusRejected:
		return sqlc.RegistrationStatus(raw), true
	default:
		return "", false
	}
}

// IsPairType reports whether the tournament type is doubles/mixed and needs a
// partner or looking_for_partner. Team ties use a separate roster model.
// Tournament entry_fee is stored per person: a pair registration pays twice the
// fee (per team for teams).
func IsPairType(t sqlc.TournamentType) bool {
	switch t {
	case sqlc.TournamentTypeDoubles, sqlc.TournamentTypeMixed:
		return true
	default:
		return false
	}
}

type CreateRegistrationInput struct {
	TournamentID      pgtype.UUID
	PlayerID          pgtype.UUID
	PartnerID         pgtype.UUID // Valid=false if none
	LookingForPartner bool
	// SkipOpenCheck lets an organizer seat a player without registration_open.
	// Completed tournaments are still rejected.
	SkipOpenCheck bool
}

// CreateRegistration seats a player under SELECT FOR UPDATE capacity lock.
func CreateRegistration(ctx context.Context, store *db.Store, in CreateRegistrationInput) (sqlc.Registration, error) {
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return sqlc.Registration{}, err
	}
	defer tx.Rollback(ctx)
	q := store.Queries.WithTx(tx)

	tour, err := q.LockTournamentByID(ctx, in.TournamentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, ErrTournamentNotFound
		}
		return sqlc.Registration{}, err
	}
	if in.SkipOpenCheck {
		if tour.Status == sqlc.TournamentStatusCompleted {
			return sqlc.Registration{}, ErrRegistrationClosed
		}
	} else if tour.Status != sqlc.TournamentStatusRegistrationOpen {
		return sqlc.Registration{}, ErrRegistrationClosed
	}

	if in.PartnerID.Valid && uuidEqual(in.PartnerID, in.PlayerID) {
		return sqlc.Registration{}, ErrSelfPartner
	}
	if in.PartnerID.Valid && in.LookingForPartner {
		return sqlc.Registration{}, ErrInvalidPairFlags
	}

	if IsPairType(tour.Type) {
		if !in.PartnerID.Valid && !in.LookingForPartner {
			return sqlc.Registration{}, ErrPartnerRequired
		}
	} else if in.PartnerID.Valid || in.LookingForPartner {
		return sqlc.Registration{}, ErrInvalidPairFlags
	}

	existing, err := q.LockRegistrationByTournamentPlayer(ctx, sqlc.LockRegistrationByTournamentPlayerParams{
		TournamentID: in.TournamentID,
		PlayerID:     in.PlayerID,
	})
	reactivate := false
	switch {
	case err == nil:
		switch existing.Status {
		case sqlc.RegistrationStatusCancelled, sqlc.RegistrationStatusRejected:
			reactivate = true
		default:
			return sqlc.Registration{}, ErrAlreadyRegistered
		}
	case errors.Is(err, pgx.ErrNoRows):
		// first registration for this player/tournament
	default:
		return sqlc.Registration{}, err
	}

	if in.PartnerID.Valid {
		if _, err := q.GetApprovedUserByID(ctx, in.PartnerID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Registration{}, ErrPartnerNotFound
			}
			return sqlc.Registration{}, err
		}
		if err := mergeLookingPartnerSeat(ctx, q, in.TournamentID, in.PartnerID); err != nil {
			return sqlc.Registration{}, err
		}
	}

	occupied, err := q.CountOccupyingRegistrations(ctx, in.TournamentID)
	if err != nil {
		return sqlc.Registration{}, err
	}

	status := sqlc.RegistrationStatusConfirmed
	var waitlistPos pgtype.Int4
	var confirmedAt pgtype.Timestamptz
	if occupied >= tour.MaxParticipants {
		status = sqlc.RegistrationStatusWaitlist
		next, err := q.NextWaitlistPosition(ctx, in.TournamentID)
		if err != nil {
			return sqlc.Registration{}, err
		}
		waitlistPos = pgtype.Int4{Int32: next, Valid: true}
	} else {
		confirmedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	}

	var reg sqlc.Registration
	if reactivate {
		reg, err = q.ReactivateRegistration(ctx, sqlc.ReactivateRegistrationParams{
			TournamentID:      in.TournamentID,
			PlayerID:          in.PlayerID,
			PartnerID:         in.PartnerID,
			LookingForPartner: in.LookingForPartner,
			Status:            status,
			WaitlistPosition:  waitlistPos,
			ConfirmedAt:       confirmedAt,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Registration{}, ErrAlreadyRegistered
			}
			return sqlc.Registration{}, err
		}
	} else {
		reg, err = q.CreateRegistration(ctx, sqlc.CreateRegistrationParams{
			TournamentID:      in.TournamentID,
			PlayerID:          in.PlayerID,
			PartnerID:         in.PartnerID,
			LookingForPartner: in.LookingForPartner,
			Status:            status,
			WaitlistPosition:  waitlistPos,
			ConfirmedAt:       confirmedAt,
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return sqlc.Registration{}, ErrAlreadyRegistered
			}
			return sqlc.Registration{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return sqlc.Registration{}, err
	}
	return reg, nil
}

// CancelRegistration cancels the player's active entry and promotes waitlist if needed.
func CancelRegistration(ctx context.Context, store *db.Store, tournamentID, playerID pgtype.UUID) (sqlc.Registration, error) {
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return sqlc.Registration{}, err
	}
	defer tx.Rollback(ctx)
	q := store.Queries.WithTx(tx)

	if _, err := q.LockTournamentByID(ctx, tournamentID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, ErrTournamentNotFound
		}
		return sqlc.Registration{}, err
	}

	before, err := q.LockRegistrationByTournamentPlayer(ctx, sqlc.LockRegistrationByTournamentPlayerParams{
		TournamentID: tournamentID,
		PlayerID:     playerID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, ErrNotRegistered
		}
		return sqlc.Registration{}, err
	}
	wasOccupying := before.Status == sqlc.RegistrationStatusConfirmed ||
		before.Status == sqlc.RegistrationStatusPending

	reg, err := q.CancelRegistration(ctx, sqlc.CancelRegistrationParams{
		TournamentID: tournamentID,
		PlayerID:     playerID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, ErrNotRegistered
		}
		return sqlc.Registration{}, err
	}

	if wasOccupying {
		tour, err := q.GetTournamentByID(ctx, tournamentID)
		if err != nil {
			return sqlc.Registration{}, err
		}
		occupied, err := q.CountOccupyingRegistrations(ctx, tournamentID)
		if err != nil {
			return sqlc.Registration{}, err
		}
		if occupied < tour.MaxParticipants {
			wait, err := q.LockOldestWaitlist(ctx, tournamentID)
			if err == nil {
				if _, err := q.PromoteRegistration(ctx, wait.ID); err != nil {
					return sqlc.Registration{}, err
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Registration{}, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return sqlc.Registration{}, err
	}
	return reg, nil
}

// UpdateRegistrationStatus lets an organizer move a registration between statuses.
// Capacity is enforced when entering confirmed/pending from a non-occupying status.
// Freeing an occupying seat promotes the oldest waitlist entry (same as cancel).
// promoted is set when a waitlisted player is auto-confirmed into a freed seat.
func UpdateRegistrationStatus(
	ctx context.Context,
	store *db.Store,
	tournamentID, registrationID pgtype.UUID,
	newStatusRaw string,
) (reg sqlc.Registration, promoted *sqlc.Registration, err error) {
	newStatus, ok := parseRegistrationStatus(newStatusRaw)
	if !ok {
		return sqlc.Registration{}, nil, ErrInvalidStatus
	}

	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return sqlc.Registration{}, nil, err
	}
	defer tx.Rollback(ctx)
	q := store.Queries.WithTx(tx)

	tour, err := q.LockTournamentByID(ctx, tournamentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, nil, ErrTournamentNotFound
		}
		return sqlc.Registration{}, nil, err
	}

	before, err := q.LockRegistrationByID(ctx, registrationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, nil, ErrNotRegistered
		}
		return sqlc.Registration{}, nil, err
	}
	if !uuidEqual(before.TournamentID, tournamentID) {
		return sqlc.Registration{}, nil, ErrRegistrationMismatch
	}
	if before.Status == newStatus {
		if err := tx.Commit(ctx); err != nil {
			return sqlc.Registration{}, nil, err
		}
		return before, nil, nil
	}

	wasOccupying := isOccupyingStatus(before.Status)
	willOccupy := isOccupyingStatus(newStatus)

	if willOccupy && !wasOccupying {
		occupied, err := q.CountOccupyingRegistrations(ctx, tournamentID)
		if err != nil {
			return sqlc.Registration{}, nil, err
		}
		if occupied >= tour.MaxParticipants {
			return sqlc.Registration{}, nil, ErrCapacityFull
		}
	}

	var waitlistPos pgtype.Int4
	if newStatus == sqlc.RegistrationStatusWaitlist {
		if before.Status == sqlc.RegistrationStatusWaitlist && before.WaitlistPosition.Valid {
			waitlistPos = before.WaitlistPosition
		} else {
			next, err := q.NextWaitlistPosition(ctx, tournamentID)
			if err != nil {
				return sqlc.Registration{}, nil, err
			}
			waitlistPos = pgtype.Int4{Int32: next, Valid: true}
		}
	}

	reg, err = q.SetRegistrationStatus(ctx, sqlc.SetRegistrationStatusParams{
		ID:               registrationID,
		Status:           newStatus,
		WaitlistPosition: waitlistPos,
	})
	if err != nil {
		return sqlc.Registration{}, nil, err
	}

	if wasOccupying && !willOccupy {
		occupied, err := q.CountOccupyingRegistrations(ctx, tournamentID)
		if err != nil {
			return sqlc.Registration{}, nil, err
		}
		if occupied < tour.MaxParticipants {
			// Skip the row we just moved (e.g. confirmed → waitlist) so we don't
			// immediately promote the same registration back into a seat.
			wait, err := q.LockOldestWaitlistExcept(ctx, sqlc.LockOldestWaitlistExceptParams{
				TournamentID: tournamentID,
				ID:           registrationID,
			})
			if err == nil {
				promotedReg, err := q.PromoteRegistration(ctx, wait.ID)
				if err != nil {
					return sqlc.Registration{}, nil, err
				}
				promoted = &promotedReg
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Registration{}, nil, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return sqlc.Registration{}, nil, err
	}
	return reg, promoted, nil
}

type UpdateRegistrationPairInput struct {
	TournamentID      pgtype.UUID
	RegistrationID    pgtype.UUID
	PartnerID         pgtype.UUID // Valid=false clears partner
	LookingForPartner bool
}

// UpdateRegistrationPair sets or clears the partner on an active registration.
// For doubles/mixed only. When the chosen partner has their own looking-for-partner
// entry in the same tournament, that entry is cancelled so capacity stays in pairs.
func UpdateRegistrationPair(
	ctx context.Context,
	store *db.Store,
	in UpdateRegistrationPairInput,
) (sqlc.Registration, error) {
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return sqlc.Registration{}, err
	}
	defer tx.Rollback(ctx)
	q := store.Queries.WithTx(tx)

	tour, err := q.LockTournamentByID(ctx, in.TournamentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, ErrTournamentNotFound
		}
		return sqlc.Registration{}, err
	}
	if !IsPairType(tour.Type) {
		return sqlc.Registration{}, ErrNotPairTournament
	}

	before, err := q.LockRegistrationByID(ctx, in.RegistrationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, ErrNotRegistered
		}
		return sqlc.Registration{}, err
	}
	if !uuidEqual(before.TournamentID, in.TournamentID) {
		return sqlc.Registration{}, ErrRegistrationMismatch
	}
	switch before.Status {
	case sqlc.RegistrationStatusPending, sqlc.RegistrationStatusConfirmed, sqlc.RegistrationStatusWaitlist:
	default:
		return sqlc.Registration{}, ErrNotRegistered
	}

	partnerID := in.PartnerID
	looking := in.LookingForPartner
	if partnerID.Valid && looking {
		return sqlc.Registration{}, ErrInvalidPairFlags
	}
	if partnerID.Valid && uuidEqual(partnerID, before.PlayerID) {
		return sqlc.Registration{}, ErrSelfPartner
	}
	if !partnerID.Valid && !looking {
		return sqlc.Registration{}, ErrPartnerRequired
	}

	samePartner := before.PartnerID.Valid && partnerID.Valid && uuidEqual(before.PartnerID, partnerID)
	if partnerID.Valid && !samePartner {
		if _, err := q.GetApprovedUserByID(ctx, partnerID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Registration{}, ErrPartnerNotFound
			}
			return sqlc.Registration{}, err
		}
		if err := mergeLookingPartnerSeat(ctx, q, in.TournamentID, partnerID); err != nil {
			return sqlc.Registration{}, err
		}
	}

	reg, err := q.SetRegistrationPair(ctx, sqlc.SetRegistrationPairParams{
		ID:                in.RegistrationID,
		PartnerID:         partnerID,
		LookingForPartner: looking,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, ErrNotRegistered
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return sqlc.Registration{}, ErrPartnerBusy
		}
		return sqlc.Registration{}, err
	}

	// Merging two looking seats into one pair frees capacity — promote waitlist.
	occupied, err := q.CountOccupyingRegistrations(ctx, in.TournamentID)
	if err != nil {
		return sqlc.Registration{}, err
	}
	if occupied < tour.MaxParticipants {
		wait, err := q.LockOldestWaitlist(ctx, in.TournamentID)
		if err == nil {
			if _, err := q.PromoteRegistration(ctx, wait.ID); err != nil {
				return sqlc.Registration{}, err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return sqlc.Registration{}, err
	}
	return reg, nil
}

// mergeLookingPartnerSeat cancels an unpaired looking-for-partner seat so the
// player can join another registration as partner_id. Returns ErrPartnerBusy
// when the player is already in a formed pair or still occupies a seat.
func mergeLookingPartnerSeat(ctx context.Context, q *sqlc.Queries, tournamentID, partnerID pgtype.UUID) error {
	partnerReg, err := q.LockRegistrationByTournamentPlayer(ctx, sqlc.LockRegistrationByTournamentPlayerParams{
		TournamentID: tournamentID,
		PlayerID:     partnerID,
	})
	switch {
	case err == nil:
		switch partnerReg.Status {
		case sqlc.RegistrationStatusPending, sqlc.RegistrationStatusConfirmed, sqlc.RegistrationStatusWaitlist:
			if partnerReg.PartnerID.Valid {
				return ErrPartnerBusy
			}
			if _, err := q.CancelRegistration(ctx, sqlc.CancelRegistrationParams{
				TournamentID: tournamentID,
				PlayerID:     partnerID,
			}); err != nil {
				return err
			}
		}
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return err
	}

	busy, err := q.PlayerAlreadyActiveInTournament(ctx, sqlc.PlayerAlreadyActiveInTournamentParams{
		TournamentID: tournamentID,
		PlayerID:     partnerID,
	})
	if err != nil {
		return err
	}
	if busy {
		return ErrPartnerBusy
	}
	return nil
}

// HardRemoveRegistration permanently deletes a registration (singles or pair).
// Finished matches block the delete; unfinished sides linked to the registration
// are cleared. Occupying seats free capacity and may promote the waitlist.
func HardRemoveRegistration(
	ctx context.Context,
	store *db.Store,
	tournamentID, registrationID pgtype.UUID,
) (before sqlc.Registration, promoted *sqlc.Registration, err error) {
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return sqlc.Registration{}, nil, err
	}
	defer tx.Rollback(ctx)
	q := store.Queries.WithTx(tx)

	tour, err := q.LockTournamentByID(ctx, tournamentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, nil, ErrTournamentNotFound
		}
		return sqlc.Registration{}, nil, err
	}

	before, err = q.LockRegistrationByID(ctx, registrationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Registration{}, nil, ErrNotRegistered
		}
		return sqlc.Registration{}, nil, err
	}
	if !uuidEqual(before.TournamentID, tournamentID) {
		return sqlc.Registration{}, nil, ErrRegistrationMismatch
	}

	finished, err := q.CountFinishedMatchSidesForRegistration(ctx, registrationID)
	if err != nil {
		return sqlc.Registration{}, nil, err
	}
	if finished > 0 {
		return sqlc.Registration{}, nil, ErrHasPlayedMatches
	}

	openSides, err := q.ListOpenMatchSidesForRegistration(ctx, registrationID)
	if err != nil {
		return sqlc.Registration{}, nil, err
	}
	for _, side := range openSides {
		if _, err := q.ClearMatchSidePlayers(ctx, sqlc.ClearMatchSidePlayersParams{
			MatchID: side.MatchID,
			Side:    side.Side,
			Label:   pgtype.Text{},
		}); err != nil {
			return sqlc.Registration{}, nil, err
		}
	}

	wasOccupying := isOccupyingStatus(before.Status)
	if err := q.DeleteRegistration(ctx, registrationID); err != nil {
		return sqlc.Registration{}, nil, err
	}

	if wasOccupying {
		occupied, err := q.CountOccupyingRegistrations(ctx, tournamentID)
		if err != nil {
			return sqlc.Registration{}, nil, err
		}
		if occupied < tour.MaxParticipants {
			wait, err := q.LockOldestWaitlist(ctx, tournamentID)
			if err == nil {
				promotedReg, err := q.PromoteRegistration(ctx, wait.ID)
				if err != nil {
					return sqlc.Registration{}, nil, err
				}
				promoted = &promotedReg
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Registration{}, nil, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return sqlc.Registration{}, nil, err
	}
	return before, promoted, nil
}

func uuidEqual(a, b pgtype.UUID) bool {
	return uuidx.Equal(a, b)
}
