package teams

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// RatedPlayer is a roster member with Elo used for pairing suggestions.
type RatedPlayer struct {
	PlayerID string
	Rating   float64
}

// SuggestedRubber is one inter-team mini-match proposed by rating assist.
type SuggestedRubber struct {
	Position      int    `json:"position"`
	Kind          string `json:"kind"`
	HomePlayerID  string `json:"homePlayerId"`
	HomePartnerID string `json:"homePartnerId,omitempty"`
	AwayPlayerID  string `json:"awayPlayerId"`
	AwayPartnerID string `json:"awayPartnerId,omitempty"`
}

// SuggestPairings builds a rating-based lineup draft for one team meeting.
// Home and away must be disjoint teams; the helper never places two players
// from the same input list on opposite sides.
func SuggestPairings(cfg Config, home, away []RatedPlayer) ([]SuggestedRubber, error) {
	return SuggestPairingsForRubbers(cfg, cfg.Rubbers, home, away)
}

// SuggestPairingsForRubbers suggests pairings for an explicit rubber list
// (e.g. the mini-matches already created for a living team tie).
func SuggestPairingsForRubbers(cfg Config, rubbers []Rubber, home, away []RatedPlayer) ([]SuggestedRubber, error) {
	if len(rubbers) == 0 {
		return nil, fmt.Errorf("добавьте хотя бы один мини-матч")
	}
	homeSorted := sortByRatingDesc(home)
	awaySorted := sortByRatingDesc(away)
	homeUsed := map[string]int{}
	awayUsed := map[string]int{}
	// Suggestions may reuse a player across every mini-match when rotation is on.
	// Manual saves do not enforce MaxRubbersPerPlayer either (organizer freedom).
	limit := SuggestionAppearanceLimit(cfg, len(rubbers))
	out := make([]SuggestedRubber, 0, len(rubbers))
	for i, rubber := range rubbers {
		item := SuggestedRubber{Position: i + 1, Kind: rubber.Kind}
		need := 1
		if rubber.Kind == "doubles" {
			need = 2
		}
		label := rubber.Label
		if strings.TrimSpace(label) == "" {
			if rubber.Kind == "doubles" {
				label = fmt.Sprintf("Пара %d", i+1)
			} else {
				label = fmt.Sprintf("Одиночка %d", i+1)
			}
		}
		homePick, err := takePlayers(homeSorted, homeUsed, need, limit)
		if err != nil {
			return nil, fmt.Errorf("недостаточно игроков хозяев для «%s»", label)
		}
		awayPick, err := takePlayers(awaySorted, awayUsed, need, limit)
		if err != nil {
			return nil, fmt.Errorf("недостаточно игроков гостей для «%s»", label)
		}
		item.HomePlayerID = homePick[0]
		item.AwayPlayerID = awayPick[0]
		if need == 2 {
			item.HomePartnerID = homePick[1]
			item.AwayPartnerID = awayPick[1]
		}
		out = append(out, item)
	}
	return out, nil
}

func sortByRatingDesc(in []RatedPlayer) []RatedPlayer {
	out := make([]RatedPlayer, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Rating == out[j].Rating {
			return out[i].PlayerID < out[j].PlayerID
		}
		return out[i].Rating > out[j].Rating
	})
	return out
}

// SuggestionAppearanceLimit is how often the rating assist may reuse a player
// within one meeting. Manual saves have no hard appearance cap.
func SuggestionAppearanceLimit(cfg Config, rubberCount int) int {
	if !cfg.PlayerCanPlayMultiple {
		return 1
	}
	if rubberCount < 1 {
		return 1
	}
	return rubberCount
}

// CheckSaveAppearanceLimits would reject a lineup if a hard per-player cap
// applied. It always returns nil: organizers freely assign any number of
// mini-matches per player. Kept as an explicit seam + regression hook.
func CheckSaveAppearanceLimits(_ Config, _ map[string]int) error {
	return nil
}

func takePlayers(sorted []RatedPlayer, used map[string]int, need, limit int) ([]string, error) {
	picked := make([]string, 0, need)
	for _, p := range sorted {
		if used[p.PlayerID] >= limit {
			continue
		}
		picked = append(picked, p.PlayerID)
		if len(picked) == need {
			break
		}
	}
	if len(picked) < need {
		return nil, fmt.Errorf("недостаточно игроков")
	}
	for _, id := range picked {
		used[id]++
	}
	return picked, nil
}

// RatingDistance is a helper for tests: absolute Elo gap between two players.
func RatingDistance(a, b float64) float64 {
	return math.Abs(a - b)
}
