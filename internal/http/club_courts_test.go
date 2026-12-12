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

func TestClubCourtsCRUD(t *testing.T) {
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
	slug := "crt-" + itoaSettings(suffix)
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug:     slug,
		Name:     "Courts Club",
		City:     "Пушкин",
		Status:   sqlc.ClubStatusActive,
		Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_courts WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1`, club.ID)
	})

	owner := createSettingsUser(t, store, "crt-owner-"+itoaSettings(suffix)+"@example.com")
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1`, owner.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, owner.ID)
	})
	if _, err := store.Queries.CreateClubMembership(ctx, sqlc.CreateClubMembershipParams{
		ClubID: club.ID, UserID: owner.ID, Role: sqlc.ClubMemberRoleOwner, Status: sqlc.ClubMemberStatusActive,
	}); err != nil {
		t.Fatal(err)
	}

	srv := NewWithOptions(Options{Store: store, Cfg: config.Config{AppEnv: "test", DefaultClubSlug: slug}})
	actor := &auth.SessionUser{ID: owner.ID, Email: emailString(owner.Email), Role: owner.Role, Status: owner.Status}

	createBody, _ := json.Marshal(map[string]any{
		"name":       "Корт 1",
		"surface":    "clay",
		"sort_order": 1,
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/organizer/courts", bytes.NewReader(createBody))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("X-Club-Slug", slug)
	createReq = createReq.WithContext(auth.SetUser(createReq.Context(), actor))
	createRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Court map[string]any `json:"court"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	courtID, _ := created.Court["id"].(string)
	if courtID == "" || created.Court["surface"] != "clay" || created.Court["name"] != "Корт 1" {
		t.Fatalf("court=%v", created.Court)
	}

	// second court with different surface
	create2, _ := json.Marshal(map[string]any{"name": "Корт 2", "surface": "hard"})
	req2 := httptest.NewRequest(http.MethodPost, "/api/organizer/courts", bytes.NewReader(create2))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Club-Slug", slug)
	req2 = req2.WithContext(auth.SetUser(req2.Context(), actor))
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusCreated {
		t.Fatalf("create2=%d %s", rec2.Code, rec2.Body.String())
	}

	// duplicate name
	dup, _ := json.Marshal(map[string]any{"name": "Корт 1", "surface": "grass"})
	dupReq := httptest.NewRequest(http.MethodPost, "/api/organizer/courts", bytes.NewReader(dup))
	dupReq.Header.Set("Content-Type", "application/json")
	dupReq.Header.Set("X-Club-Slug", slug)
	dupReq = dupReq.WithContext(auth.SetUser(dupReq.Context(), actor))
	dupRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("dup want 409 got %d", dupRec.Code)
	}

	// list organizer
	listReq := httptest.NewRequest(http.MethodGet, "/api/organizer/courts", nil)
	listReq.Header.Set("X-Club-Slug", slug)
	listReq = listReq.WithContext(auth.SetUser(listReq.Context(), actor))
	listRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list=%d %s", listRec.Code, listRec.Body.String())
	}
	var listed struct {
		Courts []map[string]any `json:"courts"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Courts) != 2 {
		t.Fatalf("courts=%d", len(listed.Courts))
	}

	// public list
	pubReq := httptest.NewRequest(http.MethodGet, "/api/clubs/"+slug+"/courts", nil)
	pubRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(pubRec, pubReq)
	if pubRec.Code != http.StatusOK {
		t.Fatalf("public=%d %s", pubRec.Code, pubRec.Body.String())
	}

	// patch surface
	patchBody, _ := json.Marshal(map[string]any{"surface": "carpet"})
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/organizer/courts/"+courtID, bytes.NewReader(patchBody))
	patchReq.Header.Set("Content-Type", "application/json")
	patchReq.Header.Set("X-Club-Slug", slug)
	patchReq = patchReq.WithContext(auth.SetUser(patchReq.Context(), actor))
	patchRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch=%d %s", patchRec.Code, patchRec.Body.String())
	}
	var patched struct {
		Court map[string]any `json:"court"`
	}
	if err := json.Unmarshal(patchRec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.Court["surface"] != "carpet" {
		t.Fatalf("patched=%v", patched.Court)
	}

	// delete
	delReq := httptest.NewRequest(http.MethodDelete, "/api/organizer/courts/"+courtID, nil)
	delReq.Header.Set("X-Club-Slug", slug)
	delReq = delReq.WithContext(auth.SetUser(delReq.Context(), actor))
	delRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete=%d %s", delRec.Code, delRec.Body.String())
	}

	// bad surface
	bad, _ := json.Marshal(map[string]any{"name": "Корт X", "surface": "wood"})
	badReq := httptest.NewRequest(http.MethodPost, "/api/organizer/courts", bytes.NewReader(bad))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("X-Club-Slug", slug)
	badReq = badReq.WithContext(auth.SetUser(badReq.Context(), actor))
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("bad surface want 400 got %d", badRec.Code)
	}
}

func TestParseSurfaceAndCourtName(t *testing.T) {
	if _, ok := parseSurface("clay"); !ok {
		t.Fatal("clay should pass")
	}
	if _, ok := parseSurface("WOOD"); ok {
		t.Fatal("wood should fail")
	}
	if msg := validateCourtName(""); msg == "" {
		t.Fatal("empty name should fail")
	}
	if msg := validateCourtName("Корт A"); msg != "" {
		t.Fatalf("ok name: %s", msg)
	}
}
