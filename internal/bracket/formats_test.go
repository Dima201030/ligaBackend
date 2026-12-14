package bracket_test

import (
	"testing"

	"github.com/Dima201030/ligaBackend/internal/bracket"
)

func entriesN(n int) []bracket.Entry {
	out := make([]bracket.Entry, 0, n)
	for i := 0; i < n; i++ {
		name := string(rune('A' + i))
		seed := i + 1
		out = append(out, bracket.Entry{
			PlayerID: name,
			Name:     name,
			Seed:     &seed,
			Rating:   1200 - i,
		})
	}
	return out
}

func TestRoundRobinMatchCount(t *testing.T) {
	// Odd N pads a bye slot in the circle method; count only player-vs-player.
	cases := []struct {
		n, wantPairs int
	}{
		{3, 3},
		{4, 6},
		{5, 10},
		{8, 28},
	}
	for _, tc := range cases {
		draw := bracket.Generate(bracket.FormatRoundRobin, entriesN(tc.n), bracket.Options{})
		pairs := 0
		for _, round := range draw.Rounds {
			for _, m := range round.Matches {
				if m.AutomaticWinner != 0 || m.Slot1.IsBye || m.Slot2.IsBye {
					continue
				}
				if m.Slot1.PlayerID == "" || m.Slot2.PlayerID == "" {
					t.Fatalf("empty slot in RR: %+v", m)
				}
				pairs++
			}
		}
		if pairs != tc.wantPairs {
			t.Fatalf("n=%d pairs=%d want %d (raw MatchCount=%d)", tc.n, pairs, tc.wantPairs, draw.MatchCount)
		}
	}
}

func TestGroupsPlayoffStructure(t *testing.T) {
	draw := bracket.Generate(bracket.FormatGroupsPlayoff, entriesN(8), bracket.Options{
		GroupSize:          4,
		QualifiersPerGroup: 2,
	})
	if len(draw.Groups) != 2 {
		t.Fatalf("groups=%d want 2", len(draw.Groups))
	}
	for _, g := range draw.Groups {
		// C(4,2)=6 RR matches per group
		if len(g.Matches) != 6 {
			t.Fatalf("group %s matches=%d want 6", g.Name, len(g.Matches))
		}
	}
	if len(draw.PlayoffRounds) == 0 {
		t.Fatal("missing playoff rounds")
	}
	// 4 qualifiers → SF + F (+ optional 3rd)
	playoffMatches := 0
	for _, r := range draw.PlayoffRounds {
		playoffMatches += len(r.Matches)
	}
	if playoffMatches < 2 {
		t.Fatalf("playoff matches=%d", playoffMatches)
	}
}

func TestGroupsPlayoffAllThreeQualify(t *testing.T) {
	// 6 players, groups of 3 → two groups; all three advance → 6 playoff slots → size 8.
	draw := bracket.Generate(bracket.FormatGroupsPlayoff, entriesN(6), bracket.Options{
		GroupSize:          3,
		QualifiersPerGroup: 0, // default must be 3 for groupSize 3
	})
	if len(draw.Groups) != 2 {
		t.Fatalf("groups=%d want 2", len(draw.Groups))
	}
	for _, g := range draw.Groups {
		if len(g.Entries) != 3 {
			t.Fatalf("%s entries=%d want 3", g.Name, len(g.Entries))
		}
		// Circle method pads a bye slot; count only player-vs-player pairs.
		pairs := 0
		for _, m := range g.Matches {
			if m.AutomaticWinner != 0 || m.Slot1.IsBye || m.Slot2.IsBye {
				continue
			}
			pairs++
		}
		if pairs != 3 {
			t.Fatalf("%s player pairs=%d want 3 (raw=%d)", g.Name, pairs, len(g.Matches))
		}
	}
	if draw.BracketSize != 8 {
		t.Fatalf("bracket size=%d want 8", draw.BracketSize)
	}
	if draw.Byes != 2 {
		t.Fatalf("byes=%d want 2", draw.Byes)
	}
	// Seed round should expose A1..A3 and B1..B3 placeholders.
	labels := map[string]bool{}
	for _, m := range draw.PlayoffRounds[0].Matches {
		for _, slot := range []bracket.Slot{m.Slot1, m.Slot2} {
			if slot.Placeholder != "" {
				labels[slot.Placeholder] = true
			}
		}
	}
	for _, code := range []string{"A1", "A2", "A3", "B1", "B2", "B3"} {
		if !labels[code] {
			t.Fatalf("missing playoff placeholder %s in %#v", code, labels)
		}
	}
}

func TestNormalizeQualifiers(t *testing.T) {
	cases := []struct {
		size, q, want int
	}{
		{3, 0, 3},
		{3, 1, 1},
		{3, 3, 3},
		{3, 4, 3},
		{4, 0, 2},
		{4, 2, 2},
		{4, 5, 4},
	}
	for _, tc := range cases {
		got := bracket.NormalizeQualifiers(tc.size, tc.q)
		if got != tc.want {
			t.Fatalf("size=%d q=%d got=%d want=%d", tc.size, tc.q, got, tc.want)
		}
	}
}

func TestBuildGroupsPlayoffFromAssigned(t *testing.T) {
	a := entriesN(3)
	b := entriesN(3)
	// Remap names so groups are distinct.
	for i := range b {
		b[i].PlayerID = "X" + b[i].PlayerID
		b[i].Name = "X" + b[i].Name
	}
	draw := bracket.BuildGroupsPlayoffFromAssigned([][]bracket.Entry{a, b}, bracket.Options{
		QualifiersPerGroup: 3,
	})
	if len(draw.Groups) != 2 {
		t.Fatalf("groups=%d", len(draw.Groups))
	}
	if draw.Groups[0].Entries[0].PlayerID != a[0].PlayerID {
		t.Fatalf("assignment not preserved")
	}
	if draw.BracketSize != 8 {
		t.Fatalf("size=%d", draw.BracketSize)
	}
}

func TestOlympicSeedsAndByesForSix(t *testing.T) {
	draw := bracket.Generate(bracket.FormatOlympic, entriesN(6), bracket.Options{ThirdPlace: true})
	if draw.BracketSize != 8 {
		t.Fatalf("bracket size=%d", draw.BracketSize)
	}
	if draw.Byes != 2 {
		t.Fatalf("byes=%d", draw.Byes)
	}
	byeAdvances := 0
	for _, m := range draw.Rounds[0].Matches {
		if m.AutomaticWinner != 0 {
			byeAdvances++
		}
	}
	if byeAdvances != 2 {
		t.Fatalf("auto winners=%d", byeAdvances)
	}
	if draw.ThirdPlace == nil {
		t.Fatal("expected third place match")
	}
}

func TestDoubleEliminationHasLowerAndGrandFinal(t *testing.T) {
	draw := bracket.Generate(bracket.FormatDoubleElimination, entriesN(8), bracket.Options{})
	if draw.GrandFinal == nil {
		t.Fatal("missing grand final")
	}
	if len(draw.LowerRounds) == 0 {
		t.Fatal("missing lower bracket")
	}
	if len(draw.Rounds) == 0 {
		t.Fatal("missing upper bracket")
	}
}
