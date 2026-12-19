package matches_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/matches"
	"github.com/Dima201030/ligaBackend/internal/tournaments"
	"github.com/Dima201030/ligaBackend/internal/uuidx"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestSyncGroupsAddsConfirmedPlayerToSmallestGroup(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	slug := fmt.Sprintf("gs-%d", time.Now().UnixNano())
	tour := createOpenTournament(t, store, slug, 16)
	if _, err := store.Pool.Exec(ctx, `UPDATE tournaments SET format = 'groups_playoff' WHERE id = $1`, tour.ID); err != nil {
		t.Fatal(err)
	}

	confirmPlayers(t, store, tour.ID, 7, slug)
	actor := createPlayer(t, store, fmt.Sprintf("org-%s@test.local", slug))
	if _, _, err := matches.Generate(ctx, store, matches.GenerateInput{
		TournamentID:       tour.ID,
		GroupSize:          4,
		QualifiersPerGroup: 2,
		Seeding:            "seed",
		ActorID:            actor,
	}); err != nil {
		t.Fatal(err)
	}

	before := groupPlayerIDs(t, store, tour.ID)
	if len(before) != 7 {
		t.Fatalf("generated players=%d want 7", len(before))
	}

	extra := createPlayer(t, store, fmt.Sprintf("%s-extra-%d@test.local", slug, time.Now().UnixNano()))
	if _, err := tournaments.CreateRegistration(ctx, store, tournaments.CreateRegistrationInput{
		TournamentID: tour.ID,
		PlayerID:     extra,
	}); err != nil {
		t.Fatal(err)
	}

	changed, err := matches.SyncGroupsWithConfirmedRoster(ctx, store, tour.ID, actor)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected groups to rebuild after confirmed roster grew")
	}

	after := groupPlayerIDs(t, store, tour.ID)
	extraID := uuidx.String(extra)
	if _, ok := after[extraID]; !ok {
		t.Fatalf("new player missing from groups: %#v", after)
	}
	if len(after) != 8 {
		t.Fatalf("players after sync=%d want 8", len(after))
	}
	for id := range before {
		if _, ok := after[id]; !ok {
			t.Fatalf("existing player %s disappeared from groups", id)
		}
	}

	changed, err = matches.SyncGroupsWithConfirmedRoster(ctx, store, tour.ID, actor)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("second sync should be a no-op")
	}

	got, err := store.Queries.GetTournamentByID(ctx, tour.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.BracketStatus != sqlc.BracketStatusDraft {
		t.Fatalf("status=%s want draft", got.BracketStatus)
	}
}

func groupPlayerIDs(t *testing.T, store *db.Store, tourID pgtype.UUID) map[string]struct{} {
	t.Helper()
	ctx := context.Background()
	rows, err := store.Pool.Query(ctx, `
		SELECT DISTINCT ms.player_id
		FROM matches m
		JOIN match_sides ms ON ms.match_id = m.id
		WHERE m.tournament_id = $1 AND m.stage = 'group' AND ms.player_id IS NOT NULL
	`, tourID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]struct{}{}
	for rows.Next() {
		var id pgtype.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[uuidx.String(id)] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
