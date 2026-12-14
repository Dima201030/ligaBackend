package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/config"
	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPhoneDigitsForMatch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"123", ""},
		{"+7 (916) 555-44-33", "9165554433"},
		{"89165554433", "9165554433"},
		{"79165554433", "9165554433"},
		{"+79991234567", ""}, // unreliable agent range
		{"+7 000 000-00-00", ""},
		{"+7 (916) 123-45-67", ""}, // matches junk pattern 123-45
	}
	for _, tc := range cases {
		if got := phoneDigitsForMatch(tc.in); got != tc.want {
			t.Fatalf("phoneDigitsForMatch(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestNamesEqualFold(t *testing.T) {
	t.Parallel()
	if !namesEqualFold("Иван", "Петров", "иван", " петров ") {
		t.Fatal("expected FIO match")
	}
	if namesEqualFold("Иван", "Петров", "Иван", "Сидоров") {
		t.Fatal("different last name must not match")
	}
}

func TestWritePlaceholderDuplicateConflictPayload(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	writePlaceholderDuplicateConflict(rec, sqlc.FindClubPlayerIdentityMatchesRow{
		ID:         mustUUID(t, "11111111-1111-1111-1111-111111111111"),
		Email:      pgtype.Text{String: "ivan@example.com", Valid: true},
		FirstName:  "Иван",
		LastName:   "Петров",
		UserStatus: sqlc.UserStatusApproved,
		Slug:       "petrov-ivan",
		Level:      "futures",
		Phone:      pgtype.Text{String: "+79161234567", Valid: true},
		MatchBy:    "phone",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["code"] != "player_exists" {
		t.Fatalf("code=%v", body["code"])
	}
	msg, _ := body["message"].(string)
	if msg == "" || !containsAll(msg, "телефоном", "Петров Иван", "ivan@example.com") {
		t.Fatalf("message=%q", msg)
	}
	existing, _ := body["existing_player"].(map[string]any)
	if existing["slug"] != "petrov-ivan" {
		t.Fatalf("existing=%v", existing)
	}
}

func TestCreatePlaceholderRejectsDuplicateNameAndPhone(t *testing.T) {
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
	clubSlug := "phdup-" + itoaMem(suffix)
	club, err := store.Queries.CreateClub(ctx, sqlc.CreateClubParams{
		Slug:     clubSlug,
		Name:     "Placeholder Dup Club",
		City:     "Test",
		Status:   sqlc.ClubStatusActive,
		Settings: []byte(`{"timezone":"Europe/Moscow"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE club_id=$1`, club.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM clubs WHERE id=$1`, club.ID)
	})

	org := createMemberUser(t, store, "org-"+itoaMem(suffix)+"@example.com", sqlc.UserRoleOrganizer)
	existing := createMemberUser(t, store, "player-"+itoaMem(suffix)+"@example.com", sqlc.UserRolePlayer)
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1 OR user_id=$2`, org.ID, existing.ID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1 OR id=$2`, org.ID, existing.ID)
	})

	if _, err := store.Queries.CreateClubMembership(ctx, sqlc.CreateClubMembershipParams{
		ClubID: club.ID, UserID: org.ID, Role: sqlc.ClubMemberRoleOwner, Status: sqlc.ClubMemberStatusActive,
	}); err != nil {
		t.Fatal(err)
	}

	_, err = store.Pool.Exec(ctx, `
		UPDATE users SET first_name=$2, last_name=$3 WHERE id=$1`,
		existing.ID, "Сергей", "Козлов")
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Pool.Exec(ctx, `
		UPDATE profiles SET club_id=$2, phone=$3, player_status='active' WHERE user_id=$1`,
		existing.ID, club.ID, "+7 (916) 555-44-33")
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

	nameBody, _ := json.Marshal(map[string]any{
		"first_name": "Сергей",
		"last_name":  "Козлов",
		"level":      "futures",
	})
	nameReq := asOrg(httptest.NewRequest(http.MethodPost, "/api/organizer/players", bytes.NewReader(nameBody)))
	nameRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(nameRec, nameReq)
	if nameRec.Code != http.StatusConflict {
		t.Fatalf("name conflict status=%d body=%s", nameRec.Code, nameRec.Body.String())
	}
	var nameResp map[string]any
	_ = json.Unmarshal(nameRec.Body.Bytes(), &nameResp)
	if nameResp["code"] != "player_exists" || nameResp["match_by"] != "name" {
		t.Fatalf("name resp=%v", nameResp)
	}

	phoneBody, _ := json.Marshal(map[string]any{
		"first_name": "Другой",
		"last_name":  "Человек",
		"level":      "futures",
		"phone":      "89165554433",
	})
	phoneReq := asOrg(httptest.NewRequest(http.MethodPost, "/api/organizer/players", bytes.NewReader(phoneBody)))
	phoneRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(phoneRec, phoneReq)
	if phoneRec.Code != http.StatusConflict {
		t.Fatalf("phone conflict status=%d body=%s", phoneRec.Code, phoneRec.Body.String())
	}
	var phoneResp map[string]any
	_ = json.Unmarshal(phoneRec.Body.Bytes(), &phoneResp)
	if phoneResp["code"] != "player_exists" || phoneResp["match_by"] != "phone" {
		t.Fatalf("phone resp=%v", phoneResp)
	}

	okBody, _ := json.Marshal(map[string]any{
		"first_name": "Новый",
		"last_name":  "Игрок",
		"level":      "futures",
		"phone":      "+79160001122",
	})
	okReq := asOrg(httptest.NewRequest(http.MethodPost, "/api/organizer/players", bytes.NewReader(okBody)))
	okRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusCreated {
		t.Fatalf("unique create status=%d body=%s", okRec.Code, okRec.Body.String())
	}
	var okResp struct {
		Player struct {
			ID string `json:"id"`
		} `json:"player"`
	}
	if err := json.Unmarshal(okRec.Body.Bytes(), &okResp); err != nil || okResp.Player.ID == "" {
		t.Fatalf("created payload=%s", okRec.Body.String())
	}
	createdID := mustUUID(t, okResp.Player.ID)
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM verification_tokens WHERE user_id=$1`, createdID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM club_memberships WHERE user_id=$1`, createdID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM profiles WHERE user_id=$1`, createdID)
		_, _ = store.Pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, createdID)
	})
}

func mustUUID(t *testing.T, raw string) pgtype.UUID {
	t.Helper()
	id, err := parseUUID(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
