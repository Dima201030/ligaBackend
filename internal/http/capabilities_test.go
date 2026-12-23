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
	"github.com/Dima201030/ligaBackend/internal/capabilities"
	"github.com/Dima201030/ligaBackend/internal/config"
	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestCapabilityMigrationPreservesLegacyAccess(t *testing.T) {
	store := openCapStore(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug: "capm-" + itoaMem(suffix), Name: "Cap Club", City: "Test",
		Status: sqlc.ClubStatusActive, Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1`, club.ID)
	})

	clubOrg := createAccessUser(t, store, "cap-club-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	plat := createAccessUser(t, store, "cap-plat-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOrganizer)
	admin := createAccessUser(t, store, "cap-admin-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOwner)
	super := createAccessUser(t, store, "cap-super-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleSuperadmin)
	editor := createAccessUser(t, store, "dima-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	t.Cleanup(func() {
		ids := []pgtype.UUID{clubOrg.ID, plat.ID, admin.ID, super.ID, editor.ID}
		for _, id := range ids {
			_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1`, id)
			_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, id)
		}
	})
	if _, err := store.Queries.CreateClubMembership(ctx, sqlc.CreateClubMembershipParams{
		ClubID: club.ID, UserID: clubOrg.ID, Role: sqlc.ClubMemberRoleOrganizer, Status: sqlc.ClubMemberStatusActive,
	}); err != nil {
		t.Fatal(err)
	}

	if err := applyCapabilityBackfill(ctx, store); err != nil {
		t.Fatal(err)
	}

	assertCaps(t, store, clubOrg.ID, capabilities.ClubOrganizerCaps(), false)
	assertCaps(t, store, plat.ID, capabilities.PlatformOrganizerCaps(), false)
	assertCaps(t, store, admin.ID, capabilities.AdminCaps(), true)
	assertCaps(t, store, super.ID, capabilities.SuperCaps(), true)
}

func TestCapabilityGatesAndEditor(t *testing.T) {
	store := openCapStore(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	clubSlug := "capg-" + itoaMem(suffix)
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug: clubSlug, Name: "Gate Club", City: "Test",
		Status: sqlc.ClubStatusActive, Settings: []byte(`{"timezone":"Europe/Moscow","secret":"hidden"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1`, club.ID)
	})

	editorEmail := "editor-" + itoaMem(suffix) + "@example.com"
	editor := createAccessUser(t, store, editorEmail, sqlc.UserRolePlayer)
	super := createAccessUser(t, store, "gate-super-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleSuperadmin)
	scorer := createAccessUser(t, store, "gate-score-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleSuperadmin)
	player := createAccessUser(t, store, "gate-player-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	t.Cleanup(func() {
		for _, id := range []pgtype.UUID{editor.ID, super.ID, scorer.ID, player.ID} {
			_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1`, id)
			_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, id)
		}
	})
	for _, u := range []sqlc.User{editor, super, scorer, player} {
		if _, err := store.Queries.CreateClubMembership(ctx, sqlc.CreateClubMembershipParams{
			ClubID: club.ID, UserID: u.ID, Role: sqlc.ClubMemberRolePlayer, Status: sqlc.ClubMemberStatusActive,
		}); err != nil {
			t.Fatal(err)
		}
	}
	mustSetCaps(t, store, editor.ID, capabilities.SuperCaps())
	mustSetCaps(t, store, super.ID, capabilities.SuperCaps())
	mustSetCaps(t, store, scorer.ID, []string{capabilities.Scores})
	mustSetCaps(t, store, player.ID, nil)

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{
		AppEnv: "test", DefaultClubSlug: clubSlug, CapabilityEditorEmail: editorEmail,
	}})

	as := func(u sqlc.User, method, path string, body []byte) *httptest.ResponseRecorder {
		var req *http.Request
		if body != nil {
			req = httptest.NewRequest(method, path, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		req.Header.Set("X-Club-Slug", clubSlug)
		req = req.WithContext(auth.SetUser(req.Context(), &auth.SessionUser{
			ID: u.ID, Email: emailString(u.Email), Role: u.Role, Status: u.Status,
		}))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := as(player, http.MethodGet, "/api/organizer/tournaments", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("player tournaments want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(scorer, http.MethodGet, "/api/organizer/matches", nil); rec.Code != http.StatusOK {
		t.Fatalf("scorer matches want 200, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(scorer, http.MethodGet, "/api/organizer/tournaments", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("scorer tournaments want 403, got %d", rec.Code)
	}
	if rec := as(scorer, http.MethodGet, "/api/organizer/analytics/summary", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("scorer analytics want 403, got %d", rec.Code)
	}
	if rec := as(super, http.MethodGet, "/api/organizer/analytics/summary", nil); rec.Code != http.StatusOK {
		t.Fatalf("super analytics want 200, got %d %s", rec.Code, rec.Body.String())
	}

	// Superadmin role alone cannot edit toggles.
	body, _ := json.Marshal(map[string]any{"capabilities": []string{capabilities.Analytics}})
	if rec := as(super, http.MethodPut, "/api/organizer/players/"+uuidString(player.ID)+"/capabilities", body); rec.Code != http.StatusForbidden {
		t.Fatalf("super edit want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(editor, http.MethodPut, "/api/organizer/players/"+uuidString(player.ID)+"/capabilities", body); rec.Code != http.StatusOK {
		t.Fatalf("editor edit want 200, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(player, http.MethodGet, "/api/organizer/analytics/summary", nil); rec.Code != http.StatusOK {
		t.Fatalf("player analytics after toggle want 200, got %d %s", rec.Code, rec.Body.String())
	}

	roleBody, _ := json.Marshal(map[string]string{"email": emailString(player.Email), "role": "organizer"})
	if rec := as(editor, http.MethodPost, "/api/organizer/members", roleBody); rec.Code != http.StatusForbidden {
		t.Fatalf("role grant want 403, got %d %s", rec.Code, rec.Body.String())
	}

	me := as(editor, http.MethodGet, "/api/auth/me", nil)
	if me.Code != http.StatusOK {
		t.Fatalf("me=%d %s", me.Code, me.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(me.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["can_edit_capabilities"] != true {
		t.Fatalf("editor flag=%v", payload["can_edit_capabilities"])
	}
	meSuper := as(super, http.MethodGet, "/api/auth/me", nil)
	var superPayload map[string]any
	if err := json.Unmarshal(meSuper.Body.Bytes(), &superPayload); err != nil {
		t.Fatal(err)
	}
	if superPayload["can_edit_capabilities"] == true {
		t.Fatal("non-editor superadmin must not edit toggles")
	}
}

func openCapStore(t *testing.T) *db.Store {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	store, err := db.Connect(ctx, url)
	if err != nil {
		t.Skipf("db unavailable: %v", err)
	}
	t.Cleanup(store.Close)
	return store
}

func mustSetCaps(t *testing.T, store *db.Store, id pgtype.UUID, caps []string) {
	t.Helper()
	if caps == nil {
		caps = []string{}
	}
	if err := store.Queries.SetUserCapabilities(context.Background(), sqlc.SetUserCapabilitiesParams{
		ID: id, Capabilities: capabilities.Normalize(caps),
	}); err != nil {
		t.Fatal(err)
	}
}

func applyCapabilityBackfill(ctx context.Context, store *db.Store) error {
	_, err := store.Pool.Exec(ctx, `
UPDATE users SET capabilities = ARRAY[
    'tournaments','scores','brackets','registrations','teams','players',
    'identity','files','ratings','any_club'
]::text[] WHERE role = 'organizer';
UPDATE users SET capabilities = ARRAY[
    'tournaments','scores','brackets','registrations','teams','players',
    'identity','files','ratings','any_club',
    'club_settings','club_content','audit',
    'club_members','applications','create_club'
]::text[] WHERE role = 'owner';
UPDATE users SET capabilities = ARRAY[
    'tournaments','scores','brackets','registrations','teams','players',
    'identity','files','ratings','any_club',
    'club_settings','club_content','audit',
    'club_members','applications','create_club',
    'analytics','wipe','secrets'
]::text[] WHERE role = 'superadmin';
UPDATE users u SET capabilities = ARRAY(
    SELECT DISTINCT cap FROM unnest(u.capabilities || ARRAY[
        'tournaments','scores','brackets','registrations','teams','players',
        'identity','files','ratings','club_settings','club_content','audit'
    ]::text[]) AS cap
) WHERE EXISTS (
    SELECT 1 FROM club_memberships m
    WHERE m.user_id = u.id AND m.status = 'active' AND m.role = 'organizer'
);
UPDATE users SET capabilities_ready = true
WHERE email LIKE 'cap-%@example.com' OR email LIKE 'cap-club-%@example.com' OR email LIKE 'cap-plat-%@example.com' OR email LIKE 'cap-admin-%@example.com' OR email LIKE 'cap-super-%@example.com';
`)
	return err
}

func assertCaps(t *testing.T, store *db.Store, id pgtype.UUID, want []string, forbidAnalytics bool) {
	t.Helper()
	row, err := store.Queries.GetUserCapabilities(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !row.CapabilitiesReady {
		t.Fatal("expected capabilities_ready")
	}
	got := capabilities.Normalize(row.Capabilities)
	need := capabilities.Normalize(want)
	if len(got) != len(need) {
		t.Fatalf("caps=%v want %v", got, need)
	}
	for i := range need {
		if got[i] != need[i] {
			t.Fatalf("caps=%v want %v", got, need)
		}
	}
	if forbidAnalytics && capabilities.Has(got, capabilities.Analytics) && !capabilities.Has(need, capabilities.Analytics) {
		t.Fatal("analytics leaked")
	}
}
