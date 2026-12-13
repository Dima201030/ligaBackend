package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/config"
	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// PUT /organizer/team-ties/{id}/pairings must resolve the tie via its
// tournament club, not X-Club-Slug. Kaliningrad-style cards live on a
// non-default club while the FE always sends the default tenant.
func TestSaveTeamTiePairingsCrossClub(t *testing.T) {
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
	defaultClub, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug: "pair-def-" + itoaMem(suffix), Name: "Default Club", City: "Test",
		Status: sqlc.ClubStatusActive, Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	targetClub, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug: "pair-tgt-" + itoaMem(suffix), Name: "Kaliningrad Club", City: "Test",
		Status: sqlc.ClubStatusActive, Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM team_tie_rubbers WHERE club_id=$1 OR club_id=$2`, defaultClub.ID, targetClub.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM team_ties WHERE club_id=$1 OR club_id=$2`, defaultClub.ID, targetClub.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM teams WHERE club_id=$1 OR club_id=$2`, defaultClub.ID, targetClub.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM tournaments WHERE club_id=$1 OR club_id=$2`, defaultClub.ID, targetClub.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1 OR club_id=$2`, defaultClub.ID, targetClub.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1 OR id=$2`, defaultClub.ID, targetClub.ID)
	})

	org := createPublishUser(t, store, "pair-org-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOrganizer)
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1`, org.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, org.ID)
	})

	now := time.Now().UTC()
	teamConfig := []byte(`{
		"rubbers":[{"kind":"singles","label":"Одиночка 1"}],
		"roster_min":1,"roster_max":4,"win_target":1,"allow_draw":false,
		"tiebreak":"sets","lineup_mode":"open","player_can_play_multiple":true,
		"max_rubbers_per_player":2,"game_target":0
	}`)
	tour, err := store.Queries.CreateTournament(ctx, sqlc.CreateTournamentParams{
		ClubID: targetClub.ID, Slug: "matchevaya-pair-" + itoaMem(suffix),
		Title: "Матчевая встреча", Description: "Cross-club pairings regression",
		Type: sqlc.TournamentTypeTeams, Category: "challenger", Surface: sqlc.SurfaceTypeHard,
		Format: sqlc.TournamentFormatOlympic, Status: sqlc.TournamentStatusLive,
		StartsAt:             pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true},
		RegistrationOpensAt:  pgtype.Timestamptz{Time: now.Add(-48 * time.Hour), Valid: true},
		RegistrationClosesAt: pgtype.Timestamptz{Time: now.Add(-2 * time.Hour), Valid: true},
		VenueName:            "Court", VenueCourts: 2, VenueSurface: sqlc.SurfaceTypeHard,
		EntryFee: 0, MaxParticipants: 8, Season: int32(now.Year()),
		TeamConfig: teamConfig,
	})
	if err != nil {
		t.Fatal(err)
	}

	home, err := store.Queries.CreateTeam(ctx, sqlc.CreateTeamParams{
		ClubID: targetClub.ID, TournamentID: tour.ID, Name: "Home",
	})
	if err != nil {
		t.Fatal(err)
	}
	away, err := store.Queries.CreateTeam(ctx, sqlc.CreateTeamParams{
		ClubID: targetClub.ID, TournamentID: tour.ID, Name: "Away",
	})
	if err != nil {
		t.Fatal(err)
	}
	tie, err := store.Queries.CreateTeamTie(ctx, sqlc.CreateTeamTieParams{
		ClubID: targetClub.ID, TournamentID: tour.ID, BracketKey: "T-C1",
		Stage: "main", RoundIndex: 0, Position: 0, RoundLabel: "Встреча",
		HomeTeamID: home.ID, AwayTeamID: away.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	tieID := uuidString(tie.ID)

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{AppEnv: "test", DefaultClubSlug: defaultClub.Slug}})
	withOrg := func(req *http.Request) *http.Request {
		req.Header.Set("X-Club-Slug", defaultClub.Slug) // header tenant ≠ tournament club
		return req.WithContext(auth.SetUser(req.Context(), &auth.SessionUser{
			ID: org.ID, Email: emailString(org.Email), Role: org.Role, Status: org.Status,
		}))
	}

	body, _ := json.Marshal(map[string]any{
		"publish": false,
		"rubbers": []map[string]any{
			{"position": 1, "homePlayerId": "00000000-0000-4000-8000-000000000001", "awayPlayerId": "00000000-0000-4000-8000-000000000002"},
		},
	})
	req := withOrg(httptest.NewRequest(http.MethodPut, "/api/organizer/team-ties/"+tieID+"/pairings", bytes.NewReader(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	var resp struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if rec.Code == http.StatusNotFound || resp.Message == "Встреча не найдена" {
		t.Fatalf("pairings used wrong club scope: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// No rubbers yet → conflict after auth, proving loadTeamTieForOrganizer resolved the tie.
	if rec.Code != http.StatusConflict {
		t.Fatalf("want 409 after resolving cross-club tie, got %d %s", rec.Code, rec.Body.String())
	}
	if resp.Message != "Все мини-матчи уже сыграны" && resp.Code != "all_finished" {
		t.Fatalf("unexpected response after auth: %s", rec.Body.String())
	}

	suggest := withOrg(httptest.NewRequest(http.MethodPost, "/api/organizer/team-ties/"+tieID+"/pairings/suggest", nil))
	suggestRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(suggestRec, suggest)
	if suggestRec.Code == http.StatusNotFound {
		var sugBody struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(suggestRec.Body.Bytes(), &sugBody)
		if sugBody.Message == "Встреча не найдена" {
			t.Fatalf("suggest used wrong club scope: %s", suggestRec.Body.String())
		}
	}
}
