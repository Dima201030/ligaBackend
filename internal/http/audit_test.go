package httpapi

import (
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

func TestOrganizerAuditLogsAccess(t *testing.T) {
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
	clubSlug := "aud-" + itoaMem(suffix)
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug:     clubSlug,
		Name:     "Audit Club",
		City:     "Test",
		Status:   sqlc.ClubStatusActive,
		Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM audit_log WHERE diff->>'club_id'=$1`, uuidString(club.ID))
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1`, club.ID)
	})

	owner := createAccessUser(t, store, "aud-owner-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	org := createAccessUser(t, store, "aud-org-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	platOrg := createAccessUser(t, store, "aud-plat-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOrganizer)
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1 OR user_id=$2 OR user_id=$3`, owner.ID, org.ID, platOrg.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1 OR id=$2 OR id=$3`, owner.ID, org.ID, platOrg.ID)
	})

	if _, err := store.Queries.CreateClubMembership(ctx, sqlc.CreateClubMembershipParams{
		ClubID: club.ID, UserID: owner.ID, Role: sqlc.ClubMemberRoleOwner, Status: sqlc.ClubMemberStatusActive,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Queries.CreateClubMembership(ctx, sqlc.CreateClubMembershipParams{
		ClubID: club.ID, UserID: org.ID, Role: sqlc.ClubMemberRoleOrganizer, Status: sqlc.ClubMemberStatusActive,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE profiles SET club_id=$1 WHERE user_id=$2`, club.ID, org.ID); err != nil {
		t.Fatal(err)
	}

	clubIDStr := uuidString(club.ID)
	if _, err := store.Queries.InsertAuditLog(ctx, sqlc.InsertAuditLogParams{
		ActorID:  org.ID,
		Action:   "player.update",
		Entity:   "user",
		EntityID: pgtype.Text{String: uuidString(org.ID), Valid: true},
		Diff:     []byte(`{"club_id":"` + clubIDStr + `","level":"3.0"}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Queries.InsertAuditLog(ctx, sqlc.InsertAuditLogParams{
		ActorID:  owner.ID,
		Action:   "club.update",
		Entity:   "club",
		EntityID: pgtype.Text{String: clubIDStr, Valid: true},
		Diff:     []byte(`{"club_id":"` + clubIDStr + `","name":"x"}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Queries.InsertAuditLog(ctx, sqlc.InsertAuditLogParams{
		ActorID:  org.ID,
		Action:   "player.placeholder_create",
		Entity:   "user",
		EntityID: pgtype.Text{String: uuidString(org.ID), Valid: true},
		Diff:     []byte(`{"first_name":"Acc"}`),
	}); err != nil {
		t.Fatal(err)
	}

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{AppEnv: "test", DefaultClubSlug: clubSlug}})

	unauthReq := httptest.NewRequest(http.MethodGet, "/api/organizer/audit-logs", nil)
	unauthReq.Header.Set("X-Club-Slug", clubSlug)
	unauthRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth want 401, got %d %s", unauthRec.Code, unauthRec.Body.String())
	}

	// Club organizer may read audit (club content scope).
	orgReq := httptest.NewRequest(http.MethodGet, "/api/organizer/audit-logs", nil)
	orgReq.Header.Set("X-Club-Slug", clubSlug)
	orgReq = orgReq.WithContext(auth.SetUser(orgReq.Context(), &auth.SessionUser{
		ID: org.ID, Email: emailString(org.Email), Role: org.Role, Status: org.Status,
	}))
	orgRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(orgRec, orgReq)
	if orgRec.Code != http.StatusOK {
		t.Fatalf("club org want 200, got %d %s", orgRec.Code, orgRec.Body.String())
	}

	// Platform organizer without club membership has no club content.
	platReq := httptest.NewRequest(http.MethodGet, "/api/organizer/audit-logs", nil)
	platReq.Header.Set("X-Club-Slug", clubSlug)
	platReq = platReq.WithContext(auth.SetUser(platReq.Context(), &auth.SessionUser{
		ID: platOrg.ID, Email: emailString(platOrg.Email), Role: platOrg.Role, Status: platOrg.Status,
	}))
	platRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(platRec, platReq)
	if platRec.Code != http.StatusForbidden {
		t.Fatalf("platform org want 403, got %d %s", platRec.Code, platRec.Body.String())
	}

	ownerReq := httptest.NewRequest(http.MethodGet, "/api/organizer/audit-logs", nil)
	ownerReq.Header.Set("X-Club-Slug", clubSlug)
	ownerReq = ownerReq.WithContext(auth.SetUser(ownerReq.Context(), &auth.SessionUser{
		ID: owner.ID, Email: emailString(owner.Email), Role: owner.Role, Status: owner.Status,
	}))
	ownerRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ownerRec, ownerReq)
	if ownerRec.Code != http.StatusOK {
		t.Fatalf("owner want 200, got %d %s", ownerRec.Code, ownerRec.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(ownerRec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["club_slug"] != clubSlug {
		t.Fatalf("club_slug=%v", body["club_slug"])
	}
	items, ok := body["items"].([]any)
	if !ok {
		t.Fatalf("items missing: %v", body)
	}
	if len(items) != 3 {
		t.Fatalf("want 3 journal items, got %d: %v", len(items), items)
	}
	actions := map[string]bool{}
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		action, _ := item["action"].(string)
		actions[action] = true
	}
	if !actions["player.update"] || !actions["club.update"] || !actions["player.placeholder_create"] {
		t.Fatalf("actions=%v", actions)
	}
	total, _ := body["total"].(float64)
	if int(total) != 3 {
		t.Fatalf("total=%v", body["total"])
	}
}
