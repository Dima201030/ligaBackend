package rating

import (
	"context"
	"errors"
	"time"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// RevertTournamentPointsTx deletes tournament-kind rating events and rebuilds
// profile points for every affected player, including those left with zero.
func RevertTournamentPointsTx(ctx context.Context, q *sqlc.Queries, tour sqlc.Tournament) error {
	players, err := q.ListTournamentRatingEventPlayers(ctx, tour.ID)
	if err != nil {
		return err
	}
	if err := q.DeleteTournamentRatingEvents(ctx, tour.ID); err != nil {
		return err
	}
	if len(players) == 0 {
		return nil
	}
	return recalcPlayersPointsTx(ctx, q, tour.Season, players, time.Now())
}

func recalcPlayersPointsTx(
	ctx context.Context,
	q *sqlc.Queries,
	season int32,
	players []pgtype.UUID,
	now time.Time,
) error {
	byClub := map[string][]pgtype.UUID{}
	clubIDs := map[string]pgtype.UUID{}
	for _, playerID := range players {
		prof, err := q.GetProfileByUserID(ctx, playerID)
		if err != nil {
			return err
		}
		key := uuidString(prof.ClubID)
		byClub[key] = append(byClub[key], playerID)
		clubIDs[key] = prof.ClubID
	}
	for key, ids := range byClub {
		if err := recalcClubPlayersPointsTx(ctx, q, clubIDs[key], season, ids, now); err != nil {
			return err
		}
	}
	return nil
}

func recalcClubPlayersPointsTx(
	ctx context.Context,
	q *sqlc.Queries,
	clubID pgtype.UUID,
	season int32,
	players []pgtype.UUID,
	now time.Time,
) error {
	_, coeffs, err := loadConfig(ctx, q, clubID, season)
	if err != nil {
		if errors.Is(err, ErrConfigNotFound) {
			for _, playerID := range players {
				if _, setErr := q.SetProfilePointsBreakdown(ctx, sqlc.SetProfilePointsBreakdownParams{
					UserID:        playerID,
					SinglesPoints: 0,
					DoublesPoints: 0,
				}); setErr != nil {
					return setErr
				}
			}
			return nil
		}
		return err
	}
	weeks := coeffs.WindowWeeks
	if weeks <= 0 {
		weeks = DefaultCoeffs.WindowWeeks
	}
	since := now.UTC().Add(-time.Duration(weeks) * 7 * 24 * time.Hour)
	rows, err := q.ListTournamentPointEventsInWindow(ctx, sqlc.ListTournamentPointEventsInWindowParams{
		ClubID:    clubID,
		CreatedAt: pgtype.Timestamptz{Time: since, Valid: true},
	})
	if err != nil {
		return err
	}

	type buckets struct {
		singles []int
		doubles []int
	}
	byPlayer := map[string]*buckets{}
	for _, row := range rows {
		key := uuidString(row.PlayerID)
		b, ok := byPlayer[key]
		if !ok {
			b = &buckets{}
			byPlayer[key] = b
		}
		delta := int(row.PointsDelta)
		if NormalizeDiscipline(row.Discipline) == DisciplineDoubles {
			b.doubles = append(b.doubles, delta)
		} else {
			b.singles = append(b.singles, delta)
		}
	}

	for _, playerID := range players {
		b := byPlayer[uuidString(playerID)]
		singles, doubles := 0, 0
		if b != nil {
			br := SplitBestWindowSums(b.singles, b.doubles, coeffs)
			singles, doubles = br.Singles, br.Doubles
		}
		if _, err := q.SetProfilePointsBreakdown(ctx, sqlc.SetProfilePointsBreakdownParams{
			UserID:        playerID,
			SinglesPoints: int32(singles),
			DoublesPoints: int32(doubles),
		}); err != nil {
			return err
		}
	}
	return nil
}
