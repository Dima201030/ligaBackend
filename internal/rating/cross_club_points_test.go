package rating_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Dima201030/ligaBackend/internal/clubs"
	"github.com/Dima201030/ligaBackend/internal/crypto"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/rating"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestRecalcOtherClubKeepsHomeTournamentPoints(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	season := int32(2026)

	home := clubs.DefaultUUID()
	if _, err := store.Queries.GetLatestRatingConfig(ctx, sqlc.GetLatestRatingConfigParams{
		ClubID: home,
		Season: season,
	}); err != nil {
		t.Skipf("home rating config missing: %v", err)
	}

	other, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug:     "pts-" + suffix[len(suffix)-8:],
		Name:     "Points Club",
		City:     "Test",
		Status:   sqlc.ClubStatusActive,
		Settings: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	coeffs, err := json.Marshal(rating.DefaultCoeffs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Queries.InsertRatingConfig(ctx, sqlc.InsertRatingConfigParams{
		ClubID:       other.ID,
		Season:       season,
		Version:      1,
		Coefficients: coeffs,
	}); err != nil {
		t.Fatal(err)
	}

	hash, err := crypto.HashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	user, err := store.Queries.CreateUserVerified(ctx, sqlc.CreateUserVerifiedParams{
		Email:        pgtype.Text{String: "cross-pts-" + suffix + "@example.com", Valid: true},
		PasswordHash: hash,
		FirstName:    "Cross",
		LastName:     "Club",
		Role:         sqlc.UserRolePlayer,
		Status:       sqlc.UserStatusApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Queries.CreateProfile(ctx, rating.NewProfileParams(
		user.ID, home, pgtype.Text{}, "futures", "Cross", "Club",
	)); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	mkTour := func(clubID pgtype.UUID, slug string) sqlc.Tournament {
		t.Helper()
		tour, err := store.Queries.CreateTournament(ctx, sqlc.CreateTournamentParams{
			ClubID:               clubID,
			Slug:                 slug,
			Title:                "Cross club points",
			Description:          "d",
			Type:                 sqlc.TournamentTypeSingles,
			Category:             "futures",
			Surface:              sqlc.SurfaceTypeHard,
			Format:               sqlc.TournamentFormatOlympic,
			Status:               sqlc.TournamentStatusCompleted,
			StartsAt:             pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true},
			RegistrationOpensAt:  pgtype.Timestamptz{Time: now.Add(-48 * time.Hour), Valid: true},
			RegistrationClosesAt: pgtype.Timestamptz{Time: now.Add(-2 * time.Hour), Valid: true},
			VenueName:            "Court",
			VenueAddress:         "Addr",
			VenueCourts:          1,
			VenueSurface:         sqlc.SurfaceTypeHard,
			MaxParticipants:      8,
			Season:               season,
			TeamConfig:           []byte(`{}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		return tour
	}
	homeTour := mkTour(home, "home-pts-"+suffix)
	awayTour := mkTour(other.ID, "away-pts-"+suffix)

	insert := func(tourID pgtype.UUID, discipline string, points int32) {
		t.Helper()
		if _, err := store.Queries.InsertRatingEvent(ctx, sqlc.InsertRatingEventParams{
			PlayerID:     user.ID,
			TournamentID: tourID,
			Kind:         sqlc.RatingEventKindTournament,
			Discipline:   discipline,
			PointsDelta:  points,
			RatingDelta:  0,
			RatingAfter:  1200,
			PointsAfter:  points,
			Reason:       "test tournament points",
		}); err != nil {
			t.Fatal(err)
		}
	}
	insert(homeTour.ID, rating.DisciplineSingles, 360)
	insert(awayTour.ID, rating.DisciplineDoubles, 22)

	if _, err := store.Queries.SetProfilePointsBreakdown(ctx, sqlc.SetProfilePointsBreakdownParams{
		UserID:        user.ID,
		SinglesPoints: 360,
		DoublesPoints: 22,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := rating.RecalcPointsFromWindow(ctx, store, other.ID, season, time.Now()); err != nil {
		t.Fatal(err)
	}
	prof, err := store.Queries.GetProfileByUserID(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if prof.SinglesPoints != 360 || prof.DoublesPoints != 22 || prof.Points != 382 {
		t.Fatalf("other-club recalc changed points: singles=%d doubles=%d total=%d",
			prof.SinglesPoints, prof.DoublesPoints, prof.Points)
	}
	if prof.Rating != 1200 {
		t.Fatalf("rating changed: %v", prof.Rating)
	}

	if _, err := rating.RecalcPointsFromWindow(ctx, store, home, season, time.Now()); err != nil {
		t.Fatal(err)
	}
	prof, err = store.Queries.GetProfileByUserID(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if prof.SinglesPoints != 360 || prof.DoublesPoints != 22 || prof.Points != 382 {
		t.Fatalf("home recalc dropped other-club points: singles=%d doubles=%d total=%d",
			prof.SinglesPoints, prof.DoublesPoints, prof.Points)
	}
}
