package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Dima201030/ligaBackend/internal/config"
	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/tournaments"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPublicTournamentListIncludesConfirmedCount(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	store, err := db.Connect(ctx, url)
	if err != nil {
		t.Skipf("db unavailable: %v", err)
	}
	t.Cleanup(store.Close)

	suffix := time.Now().UnixNano()
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug: "cnt-" + itoaMem(suffix), Name: "Count Club", City: "Test",
		Status: sqlc.ClubStatusActive, Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM registrations WHERE tournament_id IN (SELECT id FROM tournaments WHERE club_id=$1)`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM tournaments WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1`, club.ID)
	})

	p1 := createPublishUser(t, store, "cnt-p1-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	p2 := createPublishUser(t, store, "cnt-p2-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	p3 := createPublishUser(t, store, "cnt-p3-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	p4 := createPublishUser(t, store, "cnt-p4-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(),
			`DELETE FROM profiles WHERE user_id=$1 OR user_id=$2 OR user_id=$3 OR user_id=$4`,
			p1.ID, p2.ID, p3.ID, p4.ID)
		_, _ = store.Pool.Exec(context.Background(),
			`DELETE FROM users WHERE id=$1 OR id=$2 OR id=$3 OR id=$4`,
			p1.ID, p2.ID, p3.ID, p4.ID)
	})

	now := time.Now().UTC()
	singles, err := store.Queries.CreateTournament(ctx, sqlc.CreateTournamentParams{
		ClubID: club.ID, Slug: "singles-cnt-" + itoaMem(suffix),
		Title: "Singles Count", Description: "confirmed_count regression",
		Type: sqlc.TournamentTypeSingles, Category: "challenger", Surface: sqlc.SurfaceTypeHard,
		Format: sqlc.TournamentFormatOlympic, Status: sqlc.TournamentStatusRegistrationOpen,
		StartsAt:             pgtype.Timestamptz{Time: now.Add(48 * time.Hour), Valid: true},
		RegistrationOpensAt:  pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true},
		RegistrationClosesAt: pgtype.Timestamptz{Time: now.Add(24 * time.Hour), Valid: true},
		VenueName:            "Court", VenueCourts: 2, VenueSurface: sqlc.SurfaceTypeHard,
		EntryFee: 0, MaxParticipants: 16, Season: int32(now.Year()),
	})
	if err != nil {
		t.Fatal(err)
	}
	doubles, err := store.Queries.CreateTournament(ctx, sqlc.CreateTournamentParams{
		ClubID: club.ID, Slug: "doubles-cnt-" + itoaMem(suffix),
		Title: "Doubles Count", Description: "pair seat count",
		Type: sqlc.TournamentTypeDoubles, Category: "challenger", Surface: sqlc.SurfaceTypeHard,
		Format: sqlc.TournamentFormatOlympic, Status: sqlc.TournamentStatusRegistrationOpen,
		StartsAt:             pgtype.Timestamptz{Time: now.Add(72 * time.Hour), Valid: true},
		RegistrationOpensAt:  pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true},
		RegistrationClosesAt: pgtype.Timestamptz{Time: now.Add(36 * time.Hour), Valid: true},
		VenueName:            "Court", VenueCourts: 2, VenueSurface: sqlc.SurfaceTypeHard,
		EntryFee: 0, MaxParticipants: 8, Season: int32(now.Year()),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := tournaments.CreateRegistration(ctx, store, tournaments.CreateRegistrationInput{
		TournamentID: singles.ID, PlayerID: p1.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tournaments.CreateRegistration(ctx, store, tournaments.CreateRegistrationInput{
		TournamentID: singles.ID, PlayerID: p2.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tournaments.CreateRegistration(ctx, store, tournaments.CreateRegistrationInput{
		TournamentID: doubles.ID, PlayerID: p3.ID, PartnerID: p4.ID,
	}); err != nil {
		t.Fatal(err)
	}

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{AppEnv: "test", DefaultClubSlug: club.Slug}})

	listReq := httptest.NewRequest(http.MethodGet, "/api/tournaments?status=upcoming", nil)
	listReq.Header.Set("X-Club-Slug", club.Slug)
	listRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listBody struct {
		Tournaments []struct {
			Slug           string `json:"slug"`
			ConfirmedCount *int32 `json:"confirmed_count"`
		} `json:"tournaments"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listBody); err != nil {
		t.Fatal(err)
	}
	bySlug := map[string]*int32{}
	for _, item := range listBody.Tournaments {
		bySlug[item.Slug] = item.ConfirmedCount
	}
	if got := bySlug[singles.Slug]; got == nil || *got != 2 {
		t.Fatalf("singles confirmed_count=%v want 2", got)
	}
	if got := bySlug[doubles.Slug]; got == nil || *got != 1 {
		t.Fatalf("doubles confirmed_count=%v want 1 (one pair)", got)
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/tournaments/"+singles.Slug, nil)
	getReq.Header.Set("X-Club-Slug", club.Slug)
	getRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var getBody struct {
		Tournament struct {
			ConfirmedCount *int32 `json:"confirmed_count"`
		} `json:"tournament"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &getBody); err != nil {
		t.Fatal(err)
	}
	if getBody.Tournament.ConfirmedCount == nil || *getBody.Tournament.ConfirmedCount != 2 {
		t.Fatalf("detail confirmed_count=%v want 2", getBody.Tournament.ConfirmedCount)
	}
}
