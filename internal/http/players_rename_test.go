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
)

func TestUpdateOrganizerPlayerRenamesAndAudits(t *testing.T) {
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
	clubSlug := "rename-" + itoaMem(suffix)
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug:     clubSlug,
		Name:     "Rename Club",
		City:     "Test",
		Status:   sqlc.ClubStatusActive,
		Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM audit_log WHERE entity_id=$1`, uuidString(club.ID))
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1`, club.ID)
	})

	org := createMemberUser(t, store, "org-rename-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOrganizer)
	player := createMemberUser(t, store, "player-rename-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM audit_log WHERE entity_id=$1`, uuidString(player.ID))
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1 OR user_id=$2`, org.ID, player.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1 OR id=$2`, org.ID, player.ID)
	})

	if _, err := store.Queries.CreateClubMembership(ctx, sqlc.CreateClubMembershipParams{
		ClubID: club.ID, UserID: org.ID, Role: sqlc.ClubMemberRoleOrganizer, Status: sqlc.ClubMemberStatusActive,
	}); err != nil {
		t.Fatal(err)
	}
	_, err = store.Pool.Exec(ctx, `
		UPDATE users SET first_name=$2, last_name=$3 WHERE id=$1`,
		player.ID, "Иван", "Петров")
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Pool.Exec(ctx, `
		UPDATE profiles SET club_id=$2, player_status='active', level='futures' WHERE user_id=$1`,
		player.ID, club.ID)
	if err != nil {
		t.Fatal(err)
	}

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{AppEnv: "test", DefaultClubSlug: clubSlug}})
	orgEmail := emailString(org.Email)
	asOrg := func(req *http.Request) *http.Request {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Club-Slug", clubSlug)
		return req.WithContext(auth.SetUser(req.Context(), &auth.SessionUser{
			ID: org.ID, Email: orgEmail, Role: org.Role, Status: org.Status,
		}))
	}

	body, _ := json.Marshal(map[string]string{
		"first_name": "Сергей",
		"last_name":  "Козлов",
	})
	req := asOrg(httptest.NewRequest(http.MethodPatch, "/api/organizer/players/"+uuidString(player.ID), bytes.NewReader(body)))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename status=%d body=%s", rec.Code, rec.Body.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	got, _ := payload["player"].(map[string]any)
	if got["first_name"] != "Сергей" || got["last_name"] != "Козлов" {
		t.Fatalf("player=%v", got)
	}

	updated, err := store.Queries.GetUserByID(ctx, player.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.FirstName != "Сергей" || updated.LastName != "Козлов" {
		t.Fatalf("db names=%s %s", updated.FirstName, updated.LastName)
	}

	var action string
	var diffRaw []byte
	err = store.Pool.QueryRow(ctx, `
		SELECT action, diff FROM audit_log
		WHERE actor_id=$1 AND entity='user' AND entity_id=$2 AND action='player.update'
		ORDER BY created_at DESC LIMIT 1`,
		org.ID, uuidString(player.ID),
	).Scan(&action, &diffRaw)
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	var diff map[string]any
	if err := json.Unmarshal(diffRaw, &diff); err != nil {
		t.Fatal(err)
	}
	before, _ := diff["before"].(map[string]any)
	after, _ := diff["after"].(map[string]any)
	if before["first_name"] != "Иван" || before["last_name"] != "Петров" {
		t.Fatalf("audit before=%v", before)
	}
	if after["first_name"] != "Сергей" || after["last_name"] != "Козлов" {
		t.Fatalf("audit after=%v", after)
	}

	badBody, _ := json.Marshal(map[string]string{"first_name": "ТолькоИмя"})
	badReq := asOrg(httptest.NewRequest(http.MethodPatch, "/api/organizer/players/"+uuidString(player.ID), bytes.NewReader(badBody)))
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("partial name want 400, got %d", badRec.Code)
	}
}
