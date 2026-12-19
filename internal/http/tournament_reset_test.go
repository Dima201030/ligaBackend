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
	"github.com/Dima201030/ligaBackend/internal/matches"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestConfirmPhraseRequiredAndSuperadminOnly(t *testing.T) {
	if !matches.ConfirmPhraseOK("СБРОС", "Кубок") {
		t.Fatal("СБРОС must confirm")
	}
	if matches.ConfirmPhraseOK("", "Кубок") {
		t.Fatal("empty phrase must fail")
	}
}

func TestTournamentResetAccessAndConfirm(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	store, err := db.Connect(ctx, url)
	if err != nil {
		t.Skipf("db unavailable: %v", err)
	}
	t.Cleanup(store.Close)

	suffix := time.Now().UnixNano()
	clubSlug := "rst-" + itoaMem(suffix)
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug: clubSlug, Name: "Reset Club", City: "Test",
		Status: sqlc.ClubStatusActive, Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	admin := createAccessUser(t, store, "rst-admin-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOwner)
	org := createAccessUser(t, store, "rst-org-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOrganizer)
	super := createAccessUser(t, store, "rst-super-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleSuperadmin)
	player := createAccessUser(t, store, "rst-player-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)

	now := time.Now().UTC()
	title := "Тестовый сброс " + itoaMem(suffix)
	tour, err := store.Queries.CreateTournament(ctx, sqlc.CreateTournamentParams{
		ClubID: club.ID, Slug: "reset-cup-" + itoaMem(suffix),
		Title: title, Description: "reset confirm",
		Type: sqlc.TournamentTypeSingles, Category: "challenger", Surface: sqlc.SurfaceTypeHard,
		Format: sqlc.TournamentFormatOlympic, Status: sqlc.TournamentStatusScheduled,
		StartsAt:             pgtype.Timestamptz{Time: now.Add(48 * time.Hour), Valid: true},
		RegistrationOpensAt:  pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true},
		RegistrationClosesAt: pgtype.Timestamptz{Time: now.Add(24 * time.Hour), Valid: true},
		VenueName:            "Court", VenueCourts: 2, VenueSurface: sqlc.SurfaceTypeHard,
		EntryFee: 0, MaxParticipants: 16, Season: int32(now.Year()),
		TeamConfig: []byte("{}"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Queries.CreateRegistration(ctx, sqlc.CreateRegistrationParams{
		TournamentID: tour.ID,
		PlayerID:     player.ID,
		Status:       sqlc.RegistrationStatusConfirmed,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = store.Pool.Exec(bg, `DELETE FROM matches WHERE tournament_id=$1`, tour.ID)
		_, _ = store.Pool.Exec(bg, `DELETE FROM registrations WHERE tournament_id=$1`, tour.ID)
		_, _ = store.Pool.Exec(bg, `DELETE FROM tournaments WHERE id=$1`, tour.ID)
		_, _ = store.Pool.Exec(bg, `DELETE FROM profiles WHERE user_id IN ($1,$2,$3,$4)`, admin.ID, org.ID, super.ID, player.ID)
		_, _ = store.Pool.Exec(bg, `DELETE FROM users WHERE id IN ($1,$2,$3,$4)`, admin.ID, org.ID, super.ID, player.ID)
		_, _ = store.Pool.Exec(bg, `DELETE FROM clubs WHERE id=$1`, club.ID)
	})

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{AppEnv: "test", DefaultClubSlug: clubSlug}})
	path := "/api/organizer/tournaments/" + uuidString(tour.ID) + "/reset/play"

	as := func(u sqlc.User, body []byte) *httptest.ResponseRecorder {
		var req *http.Request
		if body != nil {
			req = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req = httptest.NewRequest(http.MethodPost, path, nil)
		}
		req.Header.Set("X-Club-Slug", clubSlug)
		req = req.WithContext(auth.SetUser(req.Context(), &auth.SessionUser{
			ID: u.ID, Email: emailString(u.Email), Role: u.Role, Status: u.Status,
		}))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := as(admin, []byte(`{"confirm_phrase":"СБРОС"}`)); rec.Code != http.StatusForbidden {
		t.Fatalf("admin want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(org, []byte(`{"confirm_phrase":"СБРОС"}`)); rec.Code != http.StatusForbidden {
		t.Fatalf("organizer want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(super, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing body want 400, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(super, []byte(`{"confirm_phrase":""}`)); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty phrase want 400, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(super, []byte(`{"confirm_phrase":"нет"}`)); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong phrase want 400, got %d %s", rec.Code, rec.Body.String())
	}

	okBody, _ := json.Marshal(map[string]string{"confirm_phrase": title})
	rec := as(super, okBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("super title confirm want 200, got %d %s", rec.Code, rec.Body.String())
	}

	var n int
	if err := store.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM registrations WHERE tournament_id=$1`, tour.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("registrations=%d want 1", n)
	}
}
