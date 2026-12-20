package matches

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrPlayerNotInTournament = errors.New("player not in tournament")
	ErrPlayoffSlotLocked     = errors.New("playoff slot locked")
)

// PlayoffPickInput places a confirmed player (or pair) into one unplayed playoff slot.
// Empty PlayerID restores the automatic placeholder. Played matches are left unchanged.
type PlayoffPickInput struct {
	TournamentID pgtype.UUID
	MatchID      pgtype.UUID
	Side         int16
	PlayerID     pgtype.UUID
	ActorID      pgtype.UUID
}

func playoffStage(stage string) bool {
	switch stage {
	case "playoff", "main", "lower", "third_place", "grand_final":
		return true
	default:
		return false
	}
}

func matchHasResult(status sqlc.MatchStatus) bool {
	switch status {
	case sqlc.MatchStatusCompleted, sqlc.MatchStatusWalkover, sqlc.MatchStatusDisqualified, sqlc.MatchStatusCancelled:
		return true
	default:
		return false
	}
}

func sideManual(ctx context.Context, q *sqlc.Queries, matchID pgtype.UUID, side int16) bool {
	manual, err := q.GetMatchSideManual(ctx, sqlc.GetMatchSideManualParams{MatchID: matchID, Side: side})
	return err == nil && manual
}

func playerLabel(ctx context.Context, q *sqlc.Queries, playerID, partnerID pgtype.UUID) pgtype.Text {
	name := func(id pgtype.UUID) string {
		if !id.Valid {
			return ""
		}
		user, err := q.GetUserByID(ctx, id)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(user.LastName + " " + user.FirstName)
	}
	label := name(playerID)
	if partner := name(partnerID); partner != "" {
		if label != "" {
			label += " / " + partner
		} else {
			label = partner
		}
	}
	return pgtype.Text{String: label, Valid: label != ""}
}

func sameEntrant(side sqlc.MatchSide, playerID, partnerID pgtype.UUID) bool {
	if !side.PlayerID.Valid || !playerID.Valid {
		return false
	}
	if uuidString(side.PlayerID) == uuidString(playerID) {
		return true
	}
	if partnerID.Valid && uuidString(side.PlayerID) == uuidString(partnerID) {
		return true
	}
	if side.PartnerID.Valid && uuidString(side.PartnerID) == uuidString(playerID) {
		return true
	}
	return false
}

// AssignPlayoffSlot writes the organizer's player into an existing unplayed playoff slot.
// It does not rebuild the bracket or touch scored matches.
func AssignPlayoffSlot(ctx context.Context, store *db.Store, in PlayoffPickInput) (sqlc.Tournament, error) {
	if in.Side != 1 && in.Side != 2 {
		return sqlc.Tournament{}, ErrInvalidSlot
	}

	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return sqlc.Tournament{}, err
	}
	defer tx.Rollback(ctx)
	q := store.Queries.WithTx(tx)

	tour, err := q.LockTournamentByID(ctx, in.TournamentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Tournament{}, ErrTournamentNotFound
		}
		return sqlc.Tournament{}, err
	}
	if tour.BracketStatus == sqlc.BracketStatusNone {
		return sqlc.Tournament{}, ErrBracketMissing
	}
	if tour.Type == sqlc.TournamentTypeTeams {
		return sqlc.Tournament{}, ErrTeamTournament
	}

	match, err := q.LockMatchByID(ctx, in.MatchID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Tournament{}, ErrMatchNotFound
		}
		return sqlc.Tournament{}, err
	}
	if uuidString(match.TournamentID) != uuidString(tour.ID) {
		return sqlc.Tournament{}, ErrMatchNotFound
	}
	if !playoffStage(match.Stage) {
		return sqlc.Tournament{}, ErrInvalidSlot
	}
	if matchHasResult(match.Status) {
		return sqlc.Tournament{}, ErrPlayoffSlotLocked
	}

	sides, err := q.ListMatchSidesByMatchIDs(ctx, []pgtype.UUID{match.ID})
	if err != nil {
		return sqlc.Tournament{}, err
	}
	s1, s2, ok := pairSides(sides)
	if !ok {
		return sqlc.Tournament{}, ErrSideIncomplete
	}
	target := s1
	other := s2
	if in.Side == 2 {
		target = s2
		other = s1
	}

	touched := map[string]pgtype.UUID{uuidString(match.ID): match.ID}

	if !in.PlayerID.Valid {
		if err := restorePlayoffPlaceholder(ctx, q, tour.ID, match, target); err != nil {
			return sqlc.Tournament{}, err
		}
	} else {
		reg, err := q.GetConfirmedRegistrationByPlayer(ctx, sqlc.GetConfirmedRegistrationByPlayerParams{
			TournamentID: tour.ID,
			PlayerID:     in.PlayerID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Tournament{}, ErrPlayerNotInTournament
			}
			return sqlc.Tournament{}, err
		}
		playerID := reg.PlayerID
		partnerID := reg.PartnerID
		if sameEntrant(other, playerID, partnerID) {
			return sqlc.Tournament{}, ErrInvalidSlot
		}

		occupant, occupantMatch, found, err := findRoundOccupant(ctx, q, tour.ID, match, in.Side, playerID, partnerID)
		if err != nil {
			return sqlc.Tournament{}, err
		}
		if found {
			if matchHasResult(occupantMatch.Status) {
				return sqlc.Tournament{}, ErrPlayoffSlotLocked
			}
			if err := writePickedSide(ctx, q, occupantMatch.ID, occupant.Side, target); err != nil {
				return sqlc.Tournament{}, err
			}
			if err := q.SetMatchSideManual(ctx, sqlc.SetMatchSideManualParams{
				MatchID: occupantMatch.ID,
				Side:    occupant.Side,
				Manual:  true,
			}); err != nil {
				return sqlc.Tournament{}, err
			}
			touched[uuidString(occupantMatch.ID)] = occupantMatch.ID
		}

		label := playerLabel(ctx, q, playerID, partnerID)
		if _, err := q.UpdateMatchSidePlayers(ctx, sqlc.UpdateMatchSidePlayersParams{
			MatchID:        match.ID,
			Side:           in.Side,
			PlayerID:       playerID,
			PartnerID:      partnerID,
			RegistrationID: reg.ID,
			Seed:           target.Seed,
			Label:          label,
			IsBye:          false,
		}); err != nil {
			return sqlc.Tournament{}, err
		}
		if err := q.SetMatchSideManual(ctx, sqlc.SetMatchSideManualParams{
			MatchID: match.ID,
			Side:    in.Side,
			Manual:  true,
		}); err != nil {
			return sqlc.Tournament{}, err
		}
	}

	for _, id := range touched {
		if err := reopenIfNeeded(ctx, q, id); err != nil {
			return sqlc.Tournament{}, err
		}
		if err := q.TouchOpenMatch(ctx, id); err != nil {
			return sqlc.Tournament{}, err
		}
	}

	diff, _ := json.Marshal(map[string]any{
		"match_id":  uuidString(in.MatchID),
		"side":      in.Side,
		"player_id": uuidString(in.PlayerID),
	})
	_, _ = q.InsertAuditLog(ctx, sqlc.InsertAuditLogParams{
		ActorID:  in.ActorID,
		Action:   "bracket.playoff_pick",
		Entity:   "tournament",
		EntityID: pgtype.Text{String: uuidString(tour.ID), Valid: true},
		Diff:     diff,
	})

	if err := tx.Commit(ctx); err != nil {
		return sqlc.Tournament{}, err
	}
	return tour, nil
}

func writePickedSide(ctx context.Context, q *sqlc.Queries, matchID pgtype.UUID, side int16, src sqlc.MatchSide) error {
	_, err := q.UpdateMatchSidePlayers(ctx, sqlc.UpdateMatchSidePlayersParams{
		MatchID:        matchID,
		Side:           side,
		PlayerID:       src.PlayerID,
		PartnerID:      src.PartnerID,
		RegistrationID: src.RegistrationID,
		Seed:           src.Seed,
		Label:          src.Label,
		IsBye:          src.IsBye,
	})
	return err
}

func findRoundOccupant(
	ctx context.Context,
	q *sqlc.Queries,
	tournamentID pgtype.UUID,
	match sqlc.Match,
	side int16,
	playerID, partnerID pgtype.UUID,
) (sqlc.MatchSide, sqlc.Match, bool, error) {
	allMatches, err := q.ListMatchesByTournament(ctx, tournamentID)
	if err != nil {
		return sqlc.MatchSide{}, sqlc.Match{}, false, err
	}
	sides, err := q.ListMatchSidesByTournament(ctx, tournamentID)
	if err != nil {
		return sqlc.MatchSide{}, sqlc.Match{}, false, err
	}
	byMatch := map[string]sqlc.Match{}
	for _, item := range allMatches {
		byMatch[uuidString(item.ID)] = item
	}
	for _, item := range sides {
		owner, ok := byMatch[uuidString(item.MatchID)]
		if !ok || owner.Stage != match.Stage || owner.RoundIndex != match.RoundIndex {
			continue
		}
		if uuidString(owner.ID) == uuidString(match.ID) && item.Side == side {
			continue
		}
		if sameEntrant(item, playerID, partnerID) {
			return item, owner, true, nil
		}
	}
	return sqlc.MatchSide{}, sqlc.Match{}, false, nil
}

func restorePlayoffPlaceholder(ctx context.Context, q *sqlc.Queries, tournamentID pgtype.UUID, match sqlc.Match, side sqlc.MatchSide) error {
	label := placeholderLabel(ctx, q, tournamentID, match, side)
	_, err := q.UpdateMatchSidePlayers(ctx, sqlc.UpdateMatchSidePlayersParams{
		MatchID:        match.ID,
		Side:           side.Side,
		PlayerID:       pgtype.UUID{},
		PartnerID:      pgtype.UUID{},
		RegistrationID: pgtype.UUID{},
		Seed:           side.Seed,
		Label:          label,
		IsBye:          false,
	})
	if err != nil {
		return err
	}
	return q.SetMatchSideManual(ctx, sqlc.SetMatchSideManualParams{
		MatchID: match.ID,
		Side:    side.Side,
		Manual:  false,
	})
}

func placeholderLabel(ctx context.Context, q *sqlc.Queries, tournamentID pgtype.UUID, match sqlc.Match, side sqlc.MatchSide) pgtype.Text {
	all, err := q.ListMatchesByTournament(ctx, tournamentID)
	if err == nil {
		for _, feeder := range all {
			if feeder.NextMatchID.Valid && uuidString(feeder.NextMatchID) == uuidString(match.ID) &&
				feeder.NextSlot.Valid && feeder.NextSlot.Int16 == side.Side {
				return pgtype.Text{String: "Победитель " + feeder.BracketKey, Valid: true}
			}
			if feeder.LoserNextMatchID.Valid && uuidString(feeder.LoserNextMatchID) == uuidString(match.ID) &&
				feeder.LoserNextSlot.Valid && feeder.LoserNextSlot.Int16 == side.Side {
				return pgtype.Text{String: "Проигравший " + feeder.BracketKey, Valid: true}
			}
		}
	}
	if side.Seed.Valid {
		matches, err := q.ListMatchesByTournament(ctx, tournamentID)
		if err == nil {
			sides, sideErr := q.ListMatchSidesByTournament(ctx, tournamentID)
			if sideErr == nil {
				byMatch := map[string][]sqlc.MatchSide{}
				matchByID := map[string]sqlc.Match{}
				for _, item := range matches {
					matchByID[uuidString(item.ID)] = item
				}
				for _, item := range sides {
					key := uuidString(item.MatchID)
					byMatch[key] = append(byMatch[key], item)
				}
				codes := qualifierCodesFromBracket(matches, byMatch, matchByID, collectGroupLetters(matches))
				for code, seed := range codes {
					if seed.Valid && seed.Int32 == side.Seed.Int32 {
						return pgtype.Text{String: code, Valid: true}
					}
				}
			}
		}
	}
	if side.Label.Valid && strings.TrimSpace(side.Label.String) != "" && !side.PlayerID.Valid {
		return side.Label
	}
	return pgtype.Text{String: "—", Valid: true}
}

func reopenIfNeeded(ctx context.Context, q *sqlc.Queries, matchID pgtype.UUID) error {
	match, err := q.GetMatchByID(ctx, matchID)
	if err != nil {
		return err
	}
	if match.Status != sqlc.MatchStatusBye {
		return nil
	}
	sides, err := q.ListMatchSidesByMatchIDs(ctx, []pgtype.UUID{matchID})
	if err != nil {
		return err
	}
	s1, s2, ok := pairSides(sides)
	if !ok {
		return ErrSideIncomplete
	}
	if s1.PlayerID.Valid && s2.PlayerID.Valid {
		return q.ReopenByeMatch(ctx, matchID)
	}
	return nil
}
