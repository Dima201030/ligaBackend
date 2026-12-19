package matches_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/matches"
)

func TestResetTournamentKeepsRegistrations(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	slug := fmt.Sprintf("rst-%d", time.Now().UnixNano())
	tour := createOpenTournament(t, store, slug, 16)
	ids := confirmPlayers(t, store, tour.ID, 4, slug)
	actor := createPlayer(t, store, fmt.Sprintf("org-%s@test.local", slug))

	_, _, err := matches.Generate(ctx, store, matches.GenerateInput{
		TournamentID: tour.ID,
		Seeding:      "seed",
		ActorID:      actor,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := matches.Publish(ctx, store, tour.ID, actor); err != nil {
		t.Fatal(err)
	}

	listed, err := store.Queries.ListMatchesByTournament(ctx, tour.ID)
	if err != nil {
		t.Fatal(err)
	}
	var playable sqlc.Match
	for _, m := range listed {
		if m.IsBye {
			continue
		}
		playable = m
		break
	}
	if !playable.ID.Valid {
		t.Fatal("expected a playable match")
	}
	_, err = matches.SubmitScore(ctx, store, matches.ScoreInput{
		MatchID: playable.ID,
		Sets:    []matches.SetScore{{Side1: 6, Side2: 4}, {Side1: 6, Side2: 3}},
		Version: playable.Version,
		ActorID: actor,
	})
	if err != nil {
		t.Fatal(err)
	}

	regsBefore, err := store.Queries.ListConfirmedRegistrationsForBracket(ctx, tour.ID)
	if err != nil {
		t.Fatal(err)
	}

	updated, err := matches.ResetTournament(ctx, store, matches.ResetInput{
		TournamentID: tour.ID,
		ActorID:      actor,
		Scope:        matches.ResetScopeMatches,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.BracketStatus != sqlc.BracketStatusPublished {
		t.Fatalf("match reset must keep published bracket, got %s", updated.BracketStatus)
	}
	afterMatches, err := store.Queries.ListMatchesByTournament(ctx, tour.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterMatches) != len(listed) {
		t.Fatalf("match reset deleted draw: before=%d after=%d", len(listed), len(afterMatches))
	}
	results, err := store.Queries.CountResultMatches(ctx, tour.ID)
	if err != nil {
		t.Fatal(err)
	}
	if results != 0 {
		t.Fatalf("scores remain: %d", results)
	}
	regsAfter, err := store.Queries.ListConfirmedRegistrationsForBracket(ctx, tour.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(regsAfter) != len(regsBefore) || len(regsAfter) != len(ids) {
		t.Fatalf("registrations changed: before=%d after=%d", len(regsBefore), len(regsAfter))
	}

	updated, err = matches.ResetTournament(ctx, store, matches.ResetInput{
		TournamentID: tour.ID,
		ActorID:      actor,
		Scope:        matches.ResetScopePlay,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.BracketStatus != sqlc.BracketStatusNone {
		t.Fatalf("play reset must clear bracket, got %s", updated.BracketStatus)
	}
	left, err := store.Queries.ListMatchesByTournament(ctx, tour.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("play reset left %d matches", len(left))
	}
	regsFinal, err := store.Queries.ListConfirmedRegistrationsForBracket(ctx, tour.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(regsFinal) != len(ids) {
		t.Fatalf("play reset removed registrations: %d", len(regsFinal))
	}
}
