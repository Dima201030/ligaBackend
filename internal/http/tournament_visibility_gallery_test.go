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

// Cross-club organizer mutations must use the tournament's club_id, not the
// request header tenant (no global current-club switcher).
func TestTournamentVisibilityAndGalleryCrossClub(t *testing.T) {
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
		Slug: "vis-def-" + itoaMem(suffix), Name: "Default Club", City: "Test",
		Status: sqlc.ClubStatusActive, Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	targetClub, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug: "vis-tgt-" + itoaMem(suffix), Name: "Kaliningrad Club", City: "Test",
		Status: sqlc.ClubStatusActive, Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM tournament_images WHERE club_id=$1 OR club_id=$2`, defaultClub.ID, targetClub.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM tournaments WHERE club_id=$1 OR club_id=$2`, defaultClub.ID, targetClub.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1 OR club_id=$2`, defaultClub.ID, targetClub.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1 OR id=$2`, defaultClub.ID, targetClub.ID)
	})

	org := createPublishUser(t, store, "vis-org-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOrganizer)
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1`, org.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, org.ID)
	})

	now := time.Now().UTC()
	tour, err := store.Queries.CreateTournament(ctx, sqlc.CreateTournamentParams{
		ClubID: targetClub.ID, Slug: "matchevaya-vstrecha-" + itoaMem(suffix),
		Title: "Матчевая встреча", Description: "Cross-club visibility/gallery regression",
		Type: sqlc.TournamentTypeSingles, Category: "challenger", Surface: sqlc.SurfaceTypeHard,
		Format: sqlc.TournamentFormatOlympic, Status: sqlc.TournamentStatusScheduled,
		StartsAt:             pgtype.Timestamptz{Time: now.Add(48 * time.Hour), Valid: true},
		RegistrationOpensAt:  pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true},
		RegistrationClosesAt: pgtype.Timestamptz{Time: now.Add(24 * time.Hour), Valid: true},
		VenueName:            "Court", VenueCourts: 2, VenueSurface: sqlc.SurfaceTypeHard,
		EntryFee: 0, MaxParticipants: 16, Season: int32(now.Year()),
	})
	if err != nil {
		t.Fatal(err)
	}
	tourID := uuidString(tour.ID)

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{AppEnv: "test", DefaultClubSlug: defaultClub.Slug}})
	withOrg := func(req *http.Request) *http.Request {
		req.Header.Set("X-Club-Slug", defaultClub.Slug) // header tenant ≠ tournament club
		return req.WithContext(auth.SetUser(req.Context(), &auth.SessionUser{
			ID: org.ID, Email: emailString(org.Email), Role: org.Role, Status: org.Status,
		}))
	}

	// GET organizer detail must succeed and report not hidden.
	getReq := withOrg(httptest.NewRequest(http.MethodGet, "/api/organizer/tournaments/"+tourID, nil))
	getRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get want 200, got %d %s", getRec.Code, getRec.Body.String())
	}
	var getBody struct {
		Tournament map[string]any `json:"tournament"`
		Images     []any          `json:"images"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &getBody); err != nil {
		t.Fatal(err)
	}
	if getBody.Tournament["club_slug"] != targetClub.Slug {
		t.Fatalf("club_slug=%v want %s", getBody.Tournament["club_slug"], targetClub.Slug)
	}
	if hidden, _ := getBody.Tournament["is_hidden"].(bool); hidden {
		t.Fatal("expected is_hidden=false before toggle")
	}

	// Hide from site with mismatched header tenant.
	visRaw, _ := json.Marshal(map[string]any{"hidden": true})
	visReq := withOrg(httptest.NewRequest(http.MethodPost, "/api/organizer/tournaments/"+tourID+"/visibility", bytes.NewReader(visRaw)))
	visReq.Header.Set("Content-Type", "application/json")
	visRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(visRec, visReq)
	if visRec.Code != http.StatusOK {
		t.Fatalf("visibility want 200, got %d %s", visRec.Code, visRec.Body.String())
	}
	var visBody struct {
		Hidden bool `json:"hidden"`
	}
	if err := json.Unmarshal(visRec.Body.Bytes(), &visBody); err != nil {
		t.Fatal(err)
	}
	if !visBody.Hidden {
		t.Fatal("expected hidden=true")
	}

	var storedHidden bool
	if err := store.Pool.QueryRow(ctx,
		`SELECT is_hidden FROM tournaments WHERE id=$1 AND club_id=$2`,
		tour.ID, targetClub.ID).Scan(&storedHidden); err != nil {
		t.Fatal(err)
	}
	if !storedHidden {
		t.Fatal("tournament row not marked hidden under its own club")
	}

	// Gallery list on GET must read tournament club (empty, not 404).
	getReq2 := withOrg(httptest.NewRequest(http.MethodGet, "/api/organizer/tournaments/"+tourID, nil))
	getRec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getRec2, getReq2)
	if getRec2.Code != http.StatusOK {
		t.Fatalf("get after hide want 200, got %d %s", getRec2.Code, getRec2.Body.String())
	}
	var getBody2 struct {
		Tournament map[string]any `json:"tournament"`
	}
	if err := json.Unmarshal(getRec2.Body.Bytes(), &getBody2); err != nil {
		t.Fatal(err)
	}
	if hidden, _ := getBody2.Tournament["is_hidden"].(bool); !hidden {
		t.Fatal("expected is_hidden=true after toggle")
	}

	// Clear cover path: without tour.ClubID this used to 404 with «Турнир не найден».
	clearReq := withOrg(httptest.NewRequest(http.MethodDelete, "/api/organizer/tournaments/"+tourID+"/cover", nil))
	clearRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear cover want 200, got %d %s", clearRec.Code, clearRec.Body.String())
	}

	// Delete image for a missing image should be 404 image, not tournament,
	// proving tournament auth + club scope resolved.
	delImg := withOrg(httptest.NewRequest(http.MethodDelete,
		"/api/organizer/tournaments/"+tourID+"/images/00000000-0000-4000-8000-000000000099", nil))
	delRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(delRec, delImg)
	if delRec.Code != http.StatusNotFound {
		t.Fatalf("delete missing image want 404, got %d %s", delRec.Code, delRec.Body.String())
	}
	var delBody struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(delRec.Body.Bytes(), &delBody)
	if delBody.Message == "Турнир не найден" {
		t.Fatalf("delete image used wrong club scope: %s", delRec.Body.String())
	}
}
