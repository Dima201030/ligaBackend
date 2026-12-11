package teams

import (
	"fmt"
	"sort"

	"github.com/Dima201030/ligaBackend/internal/bracket"
)

// Entry is a team seeded into a team draw.
type Entry struct {
	TeamID string
	Name   string
	Seed   *int
}

// Tie is one team meeting in the generated draw.
type Tie struct {
	BracketKey    string
	Stage         string
	RoundIndex    int
	RoundLabel    string
	Position      int
	Home          *Entry
	Away          *Entry
	NextKey       string
	NextSlot      int
	LoserNextKey  string
	LoserNextSlot int
}

func sortEntries(entries []Entry) []Entry {
	out := make([]Entry, len(entries))
	copy(out, entries)
	sort.SliceStable(out, func(i, j int) bool {
		left := 10_000 + i
		right := 10_000 + j
		if out[i].Seed != nil {
			left = *out[i].Seed
		}
		if out[j].Seed != nil {
			right = *out[j].Seed
		}
		if left == right {
			return out[i].Name < out[j].Name
		}
		return left < right
	})
	return out
}

// GenerateOlympic builds a single-elimination team draw with byes.
func GenerateOlympic(entries []Entry, thirdPlace bool) []Tie {
	ranked := sortEntries(entries)
	if len(ranked) < 2 {
		return nil
	}
	size := bracket.NextPowerOfTwo(len(ranked))
	order := bracket.SeedOrder(size)
	placed := make([]*Entry, size)
	for i, seed := range order {
		idx := seed - 1
		if idx < len(ranked) {
			e := ranked[idx]
			placed[i] = &e
		}
	}

	totalRounds := 0
	for n := size; n > 1; n /= 2 {
		totalRounds++
	}
	ties := make([]Tie, 0, size-1)
	byRound := make([][]int, totalRounds)

	for round := 0; round < totalRounds; round++ {
		count := size / (1 << (round + 1))
		for position := 0; position < count; position++ {
			key := fmt.Sprintf("T-R%dM%d", round+1, position+1)
			tie := Tie{
				BracketKey: key,
				Stage:      "main",
				RoundIndex: round,
				RoundLabel: bracket.RoundLabel(count),
				Position:   position,
			}
			if round == 0 {
				tie.Home = placed[position*2]
				tie.Away = placed[position*2+1]
			}
			if round < totalRounds-1 {
				tie.NextKey = fmt.Sprintf("T-R%dM%d", round+2, position/2+1)
				tie.NextSlot = position%2 + 1
			}
			ties = append(ties, tie)
			byRound[round] = append(byRound[round], len(ties)-1)
		}
	}

	// A first-round pairing with a single team is a bye: move that team into
	// the next round immediately and drop the empty tie later.
	keep := make([]bool, len(ties))
	for i := range keep {
		keep[i] = true
	}
	index := map[string]int{}
	for i := range ties {
		index[ties[i].BracketKey] = i
	}
	for _, i := range byRound[0] {
		t := &ties[i]
		if t.Home == nil && t.Away == nil {
			keep[i] = false
			continue
		}
		if t.Home == nil || t.Away == nil {
			keep[i] = false
			winner := t.Home
			if winner == nil {
				winner = t.Away
			}
			if t.NextKey == "" {
				continue
			}
			next := &ties[index[t.NextKey]]
			if t.NextSlot == 1 {
				next.Home = winner
			} else {
				next.Away = winner
			}
		}
	}

	result := make([]Tie, 0, len(ties))
	for i, tie := range ties {
		if keep[i] {
			result = append(result, tie)
		}
	}

	if thirdPlace && len(ranked) >= 4 {
		if len(byRound) >= 2 {
			semiRound := byRound[len(byRound)-2]
			if len(semiRound) >= 2 {
				key := "T-R3P"
				label := "Матч за третье место"
				result = append(result, Tie{
					BracketKey: key,
					Stage:      "third_place",
					RoundIndex: len(byRound) - 2,
					RoundLabel: label,
					Position:   0,
				})
				for n, i := range semiRound[:2] {
					if !keep[i] {
						continue
					}
					// Wire the semi-final loser into third place.
					for j := range result {
						if result[j].BracketKey == ties[i].BracketKey {
							result[j].LoserNextKey = key
							result[j].LoserNextSlot = n + 1
						}
					}
				}
			}
		}
	}

	return result
}

// GenerateRoundRobin builds a circle-method schedule of team ties.
func GenerateRoundRobin(entries []Entry) []Tie {
	ranked := sortEntries(entries)
	if len(ranked) < 2 {
		return nil
	}
	slots := make([]*Entry, len(ranked))
	for i := range ranked {
		e := ranked[i]
		slots[i] = &e
	}
	bye := false
	if len(slots)%2 == 1 {
		slots = append(slots, nil)
		bye = true
	}
	count := len(slots)
	rounds := count - 1
	ties := make([]Tie, 0, rounds*(count/2))
	for round := 0; round < rounds; round++ {
		position := 0
		for i := 0; i < count/2; i++ {
			home := slots[i]
			away := slots[count-1-i]
			if home == nil || away == nil {
				continue
			}
			ties = append(ties, Tie{
				BracketKey: fmt.Sprintf("T-R%dM%d", round+1, position+1),
				Stage:      "group",
				RoundIndex: round,
				RoundLabel: fmt.Sprintf("Тур %d", round+1),
				Position:   position,
				Home:       home,
				Away:       away,
			})
			position++
		}
		// Rotate all but the first slot.
		last := slots[count-1]
		copy(slots[2:], slots[1:count-1])
		slots[1] = last
	}
	_ = bye
	return ties
}
