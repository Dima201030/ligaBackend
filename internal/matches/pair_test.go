package matches

import (
	"testing"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestRequireCompletePairs(t *testing.T) {
	t.Parallel()
	regs := []sqlc.ListConfirmedRegistrationsForBracketRow{
		{PartnerID: pgtype.UUID{}},
	}
	if err := requireCompletePairs(sqlc.TournamentTypeSingles, regs); err != nil {
		t.Fatalf("singles must skip: %v", err)
	}
	if err := requireCompletePairs(sqlc.TournamentTypeDoubles, regs); err != ErrIncompletePairs {
		t.Fatalf("doubles without partner: got %v", err)
	}
	regs[0].PartnerID = pgtype.UUID{Valid: true}
	if err := requireCompletePairs(sqlc.TournamentTypeMixed, regs); err != nil {
		t.Fatalf("mixed with partner: %v", err)
	}
}

func TestPairEntryNameAndRating(t *testing.T) {
	t.Parallel()
	row := sqlc.ListConfirmedRegistrationsForBracketRow{
		PlayerFirstName: "Иван",
		PlayerLastName:  "Иванов",
		PlayerRating:    1400,
		PartnerID:       pgtype.UUID{Valid: true},
		PartnerFirstName: pgtype.Text{String: "Пётр", Valid: true},
		PartnerLastName:  pgtype.Text{String: "Петров", Valid: true},
		PartnerRating:    pgtype.Float8{Float64: 1600, Valid: true},
	}
	if got := pairEntryName(row); got != "Иванов Иван / Петров Пётр" {
		t.Fatalf("name: %q", got)
	}
	if got := pairEntryRating(row); got != 1500 {
		t.Fatalf("rating: %d", got)
	}
}
