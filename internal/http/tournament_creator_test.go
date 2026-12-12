package httpapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestCreatorJSONOmitsEmail(t *testing.T) {
	raw, err := json.Marshal(creatorJSON{
		ID:        "11111111-1111-4111-8111-111111111111",
		FirstName: "Дмитрий",
		LastName:  "Кожемякин",
	})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["email"]; ok {
		t.Fatalf("public creator JSON must not include email, got %s", raw)
	}
	if m["first_name"] != "Дмитрий" || m["last_name"] != "Кожемякин" {
		t.Fatalf("unexpected payload: %s", raw)
	}
}

func TestResolveTournamentCreatorIDOptional(t *testing.T) {
	s := &Server{}
	fallback := pgtype.UUID{
		Bytes: [16]byte{0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x41, 0x11, 0x81, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11},
		Valid: true,
	}

	got, msg := s.resolveTournamentCreatorID(context.Background(), nil, fallback)
	if msg != "" || !got.Valid || got.Bytes != fallback.Bytes {
		t.Fatalf("omit keep fallback: got=%v msg=%q", got, msg)
	}

	empty := ""
	got, msg = s.resolveTournamentCreatorID(context.Background(), &empty, fallback)
	if msg != "" || got.Valid {
		t.Fatalf("empty clears creator: got=%v msg=%q", got, msg)
	}

	bad := "not-a-uuid"
	_, msg = s.resolveTournamentCreatorID(context.Background(), &bad, fallback)
	if msg == "" {
		t.Fatal("expected validation error for bad creator id")
	}
}
