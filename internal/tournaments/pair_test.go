package tournaments_test

import (
	"testing"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/tournaments"
)

func TestIsPairType(t *testing.T) {
	t.Parallel()
	cases := []struct {
		typ  sqlc.TournamentType
		want bool
	}{
		{sqlc.TournamentTypeDoubles, true},
		{sqlc.TournamentTypeMixed, true},
		{sqlc.TournamentTypeSingles, false},
		{sqlc.TournamentTypeTeams, false},
		{sqlc.TournamentTypeCup, false},
	}
	for _, tc := range cases {
		if got := tournaments.IsPairType(tc.typ); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.typ, got, tc.want)
		}
	}
}
