package matches

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/rating"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ResetScope selects how much play state to wipe. Registrations, teams, and
// people are never touched.
type ResetScope string

const (
	ResetScopeBracket ResetScope = "bracket"
	ResetScopeMatches ResetScope = "matches"
	ResetScopePlay    ResetScope = "play"

	resetConfirmWord = "СБРОС"
)

// ResetInput is a confirmed superadmin wipe of tournament play state.
type ResetInput struct {
	TournamentID pgtype.UUID
	ActorID      pgtype.UUID
	Scope        ResetScope
}

// ConfirmPhraseOK accepts the tournament title or the word СБРОС.
func ConfirmPhraseOK(phrase, title string) bool {
	got := strings.TrimSpace(phrase)
	if got == "" {
		return false
	}
	if got == resetConfirmWord {
		return true
	}
	return got == strings.TrimSpace(title)
}

// ResetTournament wipes bracket/matches/scores according to scope.
// Players, registrations, and team rosters stay.
func ResetTournament(ctx context.Context, store *db.Store, in ResetInput) (sqlc.Tournament, error) {
	switch in.Scope {
	case ResetScopeBracket, ResetScopeMatches, ResetScopePlay:
	default:
		return sqlc.Tournament{}, ErrInvalidResetScope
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

	if err := revertTournamentRatings(ctx, q, tour); err != nil {
		return sqlc.Tournament{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM tournament_places WHERE tournament_id = $1`, tour.ID); err != nil {
		return sqlc.Tournament{}, err
	}

	switch in.Scope {
	case ResetScopeMatches:
		if tour.Type == sqlc.TournamentTypeTeams {
			if err := resetTeamMatchResults(ctx, q, tour); err != nil {
				return sqlc.Tournament{}, err
			}
		} else if err := resetIndividualMatchResults(ctx, q, tour); err != nil {
			return sqlc.Tournament{}, err
		}
	case ResetScopeBracket, ResetScopePlay:
		if err := wipeTournamentDraw(ctx, q, tour); err != nil {
			return sqlc.Tournament{}, err
		}
	}

	if _, err := q.ReopenTournamentPlay(ctx, tour.ID); err != nil {
		return sqlc.Tournament{}, err
	}
	tour, err = q.GetTournamentByID(ctx, tour.ID)
	if err != nil {
		return sqlc.Tournament{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return sqlc.Tournament{}, err
	}
	return tour, nil
}

func revertTournamentRatings(ctx context.Context, q *sqlc.Queries, tour sqlc.Tournament) error {
	matches, err := q.ListMatchesByTournament(ctx, tour.ID)
	if err != nil {
		return err
	}
	for _, m := range matches {
		if err := rating.RevertMatchElo(ctx, q, m.ID); err != nil {
			return err
		}
	}
	return rating.RevertTournamentPointsTx(ctx, q, tour)
}

func wipeTournamentDraw(ctx context.Context, q *sqlc.Queries, tour sqlc.Tournament) error {
	if tour.Type == sqlc.TournamentTypeTeams {
		if err := q.DeleteTeamRubberMatches(ctx, tour.ID); err != nil {
			return err
		}
		if err := q.DeleteTeamTiesByTournament(ctx, sqlc.DeleteTeamTiesByTournamentParams{
			ClubID:       tour.ClubID,
			TournamentID: tour.ID,
		}); err != nil {
			return err
		}
	}
	if err := q.DeleteMatchesByTournament(ctx, tour.ID); err != nil {
		return err
	}
	_, err := q.ClearTournamentBracket(ctx, tour.ID)
	return err
}

func resetIndividualMatchResults(ctx context.Context, q *sqlc.Queries, tour sqlc.Tournament) error {
	matches, err := q.ListMatchesByTournament(ctx, tour.ID)
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return nil
	}

	feeders := map[string][]feederSlot{}
	for _, m := range matches {
		if m.NextMatchID.Valid && m.NextSlot.Valid {
			key := uuidString(m.NextMatchID)
			feeders[key] = append(feeders[key], feederSlot{
				side:  m.NextSlot.Int16,
				label: "Победитель " + m.BracketKey,
			})
		}
		if m.LoserNextMatchID.Valid && m.LoserNextSlot.Valid {
			key := uuidString(m.LoserNextMatchID)
			feeders[key] = append(feeders[key], feederSlot{
				side:  m.LoserNextSlot.Int16,
				label: "Проигравший " + m.BracketKey,
			})
		}
	}

	for _, m := range matches {
		if err := q.ResetMatchPlayState(ctx, m.ID); err != nil {
			return err
		}
	}

	for _, m := range matches {
		slots, ok := feeders[uuidString(m.ID)]
		if !ok {
			continue
		}
		if err := q.ClearMatchByeFlag(ctx, m.ID); err != nil {
			return err
		}
		for _, slot := range slots {
			if _, err := q.ClearMatchSidePlayers(ctx, sqlc.ClearMatchSidePlayersParams{
				MatchID: m.ID,
				Side:    slot.side,
				Label:   pgtype.Text{String: slot.label, Valid: true},
			}); err != nil {
				return err
			}
		}
	}

	if tour.Format == sqlc.TournamentFormatGroupsPlayoff {
		if err := restoreGroupPlayoffPlaceholders(ctx, q, tour.ID); err != nil {
			return err
		}
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].RoundIndex != matches[j].RoundIndex {
			return matches[i].RoundIndex < matches[j].RoundIndex
		}
		return matches[i].Position < matches[j].Position
	})
	for pass := 0; pass < len(matches); pass++ {
		for _, m := range matches {
			if err := recomputeByeAdvancement(ctx, q, m.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

type feederSlot struct {
	side  int16
	label string
}

func restoreGroupPlayoffPlaceholders(ctx context.Context, q *sqlc.Queries, tournamentID pgtype.UUID) error {
	matches, err := q.ListMatchesByTournament(ctx, tournamentID)
	if err != nil {
		return err
	}
	sides, err := q.ListMatchSidesByTournament(ctx, tournamentID)
	if err != nil {
		return err
	}
	sidesByMatch := make(map[string][]sqlc.MatchSide, len(matches))
	matchByID := make(map[string]sqlc.Match, len(matches))
	for _, m := range matches {
		matchByID[uuidString(m.ID)] = m
	}
	for _, s := range sides {
		key := uuidString(s.MatchID)
		sidesByMatch[key] = append(sidesByMatch[key], s)
	}
	letters := collectGroupLetters(matches)
	if len(letters) == 0 {
		return nil
	}
	codes := qualifierCodesFromBracket(matches, sidesByMatch, matchByID, letters)
	if len(codes) == 0 {
		return nil
	}
	targets := findQualifierTargets(matches, sidesByMatch, codes)
	for code, side := range targets {
		seed := side.Seed
		if !seed.Valid {
			seed = codes[code]
		}
		if _, err := q.UpdateMatchSidePlayers(ctx, sqlc.UpdateMatchSidePlayersParams{
			MatchID:        side.MatchID,
			Side:           side.Side,
			PlayerID:       pgtype.UUID{},
			PartnerID:      pgtype.UUID{},
			RegistrationID: pgtype.UUID{},
			Seed:           seed,
			Label:          pgtype.Text{String: code, Valid: true},
			IsBye:          false,
		}); err != nil {
			return err
		}
	}
	return nil
}

func resetTeamMatchResults(ctx context.Context, q *sqlc.Queries, tour sqlc.Tournament) error {
	ties, err := q.ListTeamTiesByTournament(ctx, sqlc.ListTeamTiesByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		return err
	}
	destHome := map[string]struct{}{}
	destAway := map[string]struct{}{}
	for _, tie := range ties {
		if tie.NextTieID.Valid && tie.NextSlot.Valid {
			key := uuidString(tie.NextTieID)
			if tie.NextSlot.Int16 == 1 {
				destHome[key] = struct{}{}
			} else {
				destAway[key] = struct{}{}
			}
		}
		if tie.LoserNextTieID.Valid && tie.LoserNextSlot.Valid {
			key := uuidString(tie.LoserNextTieID)
			if tie.LoserNextSlot.Int16 == 1 {
				destHome[key] = struct{}{}
			} else {
				destAway[key] = struct{}{}
			}
		}
	}
	for _, tie := range ties {
		if err := q.ResetTeamTiePlay(ctx, tie.ID); err != nil {
			return err
		}
		key := uuidString(tie.ID)
		if _, ok := destHome[key]; ok {
			if err := q.SetTeamTieHomeTeam(ctx, sqlc.SetTeamTieHomeTeamParams{
				ID:         tie.ID,
				HomeTeamID: pgtype.UUID{},
			}); err != nil {
				return err
			}
		}
		if _, ok := destAway[key]; ok {
			if err := q.SetTeamTieAwayTeam(ctx, sqlc.SetTeamTieAwayTeamParams{
				ID:         tie.ID,
				AwayTeamID: pgtype.UUID{},
			}); err != nil {
				return err
			}
		}
	}

	matches, err := q.ListMatchesByTournament(ctx, tour.ID)
	if err != nil {
		return err
	}
	for _, m := range matches {
		if err := q.ResetMatchPlayState(ctx, m.ID); err != nil {
			return err
		}
	}
	return nil
}

// ErrInvalidResetScope is returned for an unknown reset scope.
var ErrInvalidResetScope = errors.New("invalid reset scope")
