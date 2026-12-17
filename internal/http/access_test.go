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
	"github.com/Dima201030/ligaBackend/internal/clubs"
	"github.com/Dima201030/ligaBackend/internal/config"
	"github.com/Dima201030/ligaBackend/internal/crypto"
	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/rating"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestCanAssignPlatformRole(t *testing.T) {
	if !canAssignPlatformRole(sqlc.UserRoleOwner, sqlc.UserRolePlayer, sqlc.UserRoleOrganizer) {
		t.Fatal("admin may assign platform organizer")
	}
	if !canAssignPlatformRole(sqlc.UserRoleOwner, sqlc.UserRoleOrganizer, sqlc.UserRoleOwner) {
		t.Fatal("admin may assign admin")
	}
	if canAssignPlatformRole(sqlc.UserRoleOwner, sqlc.UserRolePlayer, sqlc.UserRoleSuperadmin) {
		t.Fatal("admin must not assign superadmin")
	}
	if canAssignPlatformRole(sqlc.UserRoleOwner, sqlc.UserRoleSuperadmin, sqlc.UserRoleOrganizer) {
		t.Fatal("admin must not touch superadmin")
	}
	if !canAssignPlatformRole(sqlc.UserRoleSuperadmin, sqlc.UserRoleOwner, sqlc.UserRoleSuperadmin) {
		t.Fatal("superadmin may assign superadmin")
	}
	if canAssignPlatformRole(sqlc.UserRoleOrganizer, sqlc.UserRolePlayer, sqlc.UserRoleOrganizer) {
		t.Fatal("platform organizer must not assign platform roles")
	}
}

func TestActorOrganizerAccessHelpers(t *testing.T) {
	if organizerAccessTournament != "tournament" || organizerAccessClub != "club" {
		t.Fatal("access constants")
	}
	if organizerAccessAdmin != "admin" || organizerAccessSuper != "super" {
		t.Fatal("admin/super constants")
	}
}

func TestRoleMatrixAccess(t *testing.T) {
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
	clubSlug := "mtx-" + itoaMem(suffix)
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug:     clubSlug,
		Name:     "Matrix Club",
		City:     "Test",
		Status:   sqlc.ClubStatusActive,
		Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	otherSlug := "mtx2-" + itoaMem(suffix)
	other, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug:     otherSlug,
		Name:     "Other Club",
		City:     "Test",
		Status:   sqlc.ClubStatusActive,
		Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1 OR club_id=$2`, club.ID, other.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1 OR id=$2`, club.ID, other.ID)
	})

	clubOrg := createAccessUser(t, store, "mtx-cluborg-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	platOrg := createAccessUser(t, store, "mtx-platorg-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOrganizer)
	admin := createAccessUser(t, store, "mtx-admin-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOwner)
	super := createAccessUser(t, store, "mtx-super-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleSuperadmin)
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1 OR user_id=$2 OR user_id=$3 OR user_id=$4`, clubOrg.ID, platOrg.ID, admin.ID, super.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1 OR id=$2 OR id=$3 OR id=$4`, clubOrg.ID, platOrg.ID, admin.ID, super.ID)
	})

	if _, err := store.Queries.CreateClubMembership(ctx, sqlc.CreateClubMembershipParams{
		ClubID: club.ID, UserID: clubOrg.ID, Role: sqlc.ClubMemberRoleOrganizer, Status: sqlc.ClubMemberStatusActive,
	}); err != nil {
		t.Fatal(err)
	}

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{AppEnv: "test", DefaultClubSlug: clubSlug}})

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

	meAccess := func(u sqlc.User) string {
		rec := as(u, http.MethodGet, "/api/auth/me", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("me %s: %d %s", u.Role, rec.Code, rec.Body.String())
		}
		var me map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
			t.Fatal(err)
		}
		access, _ := me["organizer_access"].(string)
		return access
	}

	if got := meAccess(clubOrg); got != organizerAccessClub {
		t.Fatalf("club org access=%s want club", got)
	}
	if got := meAccess(platOrg); got != organizerAccessTournament {
		t.Fatalf("platform org access=%s want tournament", got)
	}
	if got := meAccess(admin); got != organizerAccessAdmin {
		t.Fatalf("admin access=%s want admin", got)
	}
	if got := meAccess(super); got != organizerAccessSuper {
		t.Fatalf("super access=%s want super", got)
	}

	// Club org: content OK, people forbidden, analytics forbidden
	if rec := as(clubOrg, http.MethodGet, "/api/organizer/courts", nil); rec.Code != http.StatusOK {
		t.Fatalf("club org courts want 200, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(clubOrg, http.MethodGet, "/api/organizer/members", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("club org members want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(clubOrg, http.MethodGet, "/api/organizer/analytics/summary", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("club org analytics want 403, got %d", rec.Code)
	}

	// Platform org: tournaments OK, content forbidden, people forbidden
	if rec := as(platOrg, http.MethodGet, "/api/organizer/tournaments", nil); rec.Code != http.StatusOK {
		t.Fatalf("plat org tournaments want 200, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(platOrg, http.MethodGet, "/api/organizer/courts", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("plat org courts want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(platOrg, http.MethodGet, "/api/organizer/members", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("plat org members want 403, got %d", rec.Code)
	}

	// Admin: people OK, analytics forbidden
	if rec := as(admin, http.MethodGet, "/api/organizer/members", nil); rec.Code != http.StatusOK {
		t.Fatalf("admin members want 200, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := as(admin, http.MethodGet, "/api/organizer/analytics/summary", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("admin analytics want 403, got %d", rec.Code)
	}

	// Super: analytics OK
	if rec := as(super, http.MethodGet, "/api/organizer/analytics/summary", nil); rec.Code != http.StatusOK {
		t.Fatalf("super analytics want 200, got %d %s", rec.Code, rec.Body.String())
	}

	// Club org cannot publish to other club
	ok, err := srv.canPublishTournamentToClub(
		httptest.NewRequest(http.MethodPost, "/", nil).WithContext(auth.SetUser(context.Background(), &auth.SessionUser{
			ID: clubOrg.ID, Email: emailString(clubOrg.Email), Role: clubOrg.Role, Status: clubOrg.Status,
		})),
		other.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("club org must not publish to foreign club")
	}

	// Platform org can publish to other club
	ok, err = srv.canPublishTournamentToClub(
		httptest.NewRequest(http.MethodPost, "/", nil).WithContext(auth.SetUser(context.Background(), &auth.SessionUser{
			ID: platOrg.ID, Email: emailString(platOrg.Email), Role: platOrg.Role, Status: platOrg.Status,
		})),
		other.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("platform org must publish anywhere")
	}
}

func createAccessUser(t *testing.T, store *db.Store, email string, role sqlc.UserRole) sqlc.User {
	t.Helper()
	ctx := context.Background()
	hash, err := crypto.HashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	user, err := store.Queries.CreateUserVerified(ctx, sqlc.CreateUserVerifiedParams{
		Email: textEmail(email), PasswordHash: hash, FirstName: "Acc", LastName: "Ess",
		Role: role, Status: sqlc.UserStatusApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Queries.CreateProfile(ctx, rating.NewProfileParams(user.ID, clubs.DefaultUUID(), pgtype.Text{}, "challenger", "Acc", "Ess")); err != nil {
		t.Fatal(err)
	}
	return user
}
