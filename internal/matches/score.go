package matches

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInvalidScore = errors.New("invalid score")
	ErrEmptyScore   = errors.New("empty score")
)

// SetScore is games won by side1 and side2 in one set.
type SetScore struct {
	Side1 int `json:"side1"`
	Side2 int `json:"side2"`
}

// ScoreRules controls how set scores are validated for a match.
type ScoreRules struct {
	// GameTarget is games to win one set. 0 = full tennis set.
	// N > 0 accepts first-to-N and any completed set that overshoots N
	// (e.g. regulation to 4 still accepts 6:4 if players kept going).
	GameTarget int
	// AllowSixFive accepts 6:5 and 5:6 as a finished set.
	// Groups + playoff uses this when a tiebreak from 5:5 is written that way.
	AllowSixFive bool
}

// ValidateAndDecideWinner checks set scores under full-set rules and returns
// winner side (1|2). Supports best-of-1 and best-of-3.
func ValidateAndDecideWinner(sets []SetScore) (winner int, text string, err error) {
	return ValidateAndDecideWinnerWithRules(sets, ScoreRules{})
}

// ValidateAndDecideWinnerWithRules checks set scores under optional short-set
// regulations. Overshooting the game target never rejects a clear winner.
func ValidateAndDecideWinnerWithRules(sets []SetScore, rules ScoreRules) (winner int, text string, err error) {
	if len(sets) == 0 {
		return 0, "", ErrEmptyScore
	}
	if len(sets) > 3 {
		return 0, "", fmt.Errorf("%w: максимум 3 сета", ErrInvalidScore)
	}

	wins1, wins2 := 0, 0
	parts := make([]string, 0, len(sets))

	for i, set := range sets {
		if set.Side1 < 0 || set.Side2 < 0 {
			return 0, "", fmt.Errorf("%w: отрицательный счёт в сете %d", ErrInvalidScore, i+1)
		}
		if set.Side1 > 99 || set.Side2 > 99 {
			return 0, "", fmt.Errorf("%w: счёт в сете %d должен быть от 0 до 99", ErrInvalidScore, i+1)
		}
		if set.Side1 == set.Side2 {
			return 0, "", fmt.Errorf("%w: ничья в сете %d недопустима", ErrInvalidScore, i+1)
		}
		// Match TB: deciding 3rd set, or the only set when it is a super TB (to 10).
		allowMatchTB := i == 2 || (len(sets) == 1 && (set.Side1 >= 10 || set.Side2 >= 10))
		if !validSet(set, allowMatchTB, rules) {
			return 0, "", fmt.Errorf("%w: некорректный сет %d (%d:%d)", ErrInvalidScore, i+1, set.Side1, set.Side2)
		}
		if set.Side1 > set.Side2 {
			wins1++
		} else {
			wins2++
		}
		parts = append(parts, fmt.Sprintf("%d:%d", set.Side1, set.Side2))

		// Best-of-3 already decided — no extra sets.
		if len(sets) > 1 && (wins1 >= 2 || wins2 >= 2) && i < len(sets)-1 {
			return 0, "", fmt.Errorf("%w: лишние сеты после победы", ErrInvalidScore)
		}
	}

	if wins1 == wins2 {
		return 0, "", fmt.Errorf("%w: матч не завершён — равное число сетов", ErrInvalidScore)
	}

	// Best-of-1: ровно один сет — победитель этого сета выигрывает матч.
	if len(sets) == 1 {
		winner = 1
		if wins2 > wins1 {
			winner = 2
		}
		return winner, strings.Join(parts, ", "), nil
	}

	// Best-of-3: нужно 2 выигранных сета (2:0 или 2:1).
	if wins1 < 2 && wins2 < 2 {
		if wins1+wins2 < 2 {
			return 0, "", fmt.Errorf("%w: недостаточно сетов", ErrInvalidScore)
		}
		return 0, "", fmt.Errorf("%w: для победы нужно выиграть 2 сета", ErrInvalidScore)
	}

	winner = 1
	if wins2 > wins1 {
		winner = 2
	}
	return winner, strings.Join(parts, ", "), nil
}

func validSet(set SetScore, allowMatchTB bool, rules ScoreRules) bool {
	if validFullSet(set, allowMatchTB) {
		return true
	}
	if rules.AllowSixFive && validSixFiveSet(set) {
		return true
	}
	// Short-set regulation: first to N. Overshoot past N is also accepted
	// when the winner is clear (players kept scoring after the target).
	if rules.GameTarget <= 0 {
		return false
	}
	a, b := set.Side1, set.Side2
	if a == b {
		return false
	}
	hi := a
	if b > a {
		hi = b
	}
	return hi >= rules.GameTarget
}

func validSixFiveSet(set SetScore) bool {
	return (set.Side1 == 6 && set.Side2 == 5) || (set.Side1 == 5 && set.Side2 == 6)
}

func validFullSet(set SetScore, allowMatchTB bool) bool {
	a, b := set.Side1, set.Side2
	if a < b {
		a, b = b, a
	}
	// Match tiebreak (deciding): first to 10, win by 2.
	if allowMatchTB && a >= 10 {
		return a-b >= 2
	}
	// Standard set: 6 games with margin 2, or 7-5 / 7-6.
	if a == 6 && b <= 4 {
		return true
	}
	if a == 7 && (b == 5 || b == 6) {
		return true
	}
	return false
}

// ParseSetsJSON unmarshals [[6,4],[6,3]] or [{"side1":6,"side2":4}].
// FormatPartialScoreText joins set scores for display (no full-match validation).
func FormatPartialScoreText(sets []SetScore) string {
	parts := make([]string, 0, len(sets))
	for _, set := range sets {
		parts = append(parts, fmt.Sprintf("%d:%d", set.Side1, set.Side2))
	}
	return strings.Join(parts, ", ")
}

func ParseSetsJSON(raw json.RawMessage) ([]SetScore, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, ErrEmptyScore
	}
	var pairs [][]int
	if err := json.Unmarshal(raw, &pairs); err == nil && len(pairs) > 0 {
		out := make([]SetScore, 0, len(pairs))
		for i, p := range pairs {
			if len(p) != 2 {
				return nil, fmt.Errorf("%w: сет %d должен содержать два числа", ErrInvalidScore, i+1)
			}
			if p[0] < 0 || p[1] < 0 || p[0] > 99 || p[1] > 99 {
				return nil, fmt.Errorf("%w: счёт в сете %d должен быть от 0 до 99", ErrInvalidScore, i+1)
			}
			out = append(out, SetScore{Side1: p[0], Side2: p[1]})
		}
		return out, nil
	}
	var objs []SetScore
	if err := json.Unmarshal(raw, &objs); err != nil {
		return nil, fmt.Errorf("%w: ожидается массив сетов", ErrInvalidScore)
	}
	for i, set := range objs {
		if set.Side1 < 0 || set.Side2 < 0 || set.Side1 > 99 || set.Side2 > 99 {
			return nil, fmt.Errorf("%w: счёт в сете %d должен быть от 0 до 99", ErrInvalidScore, i+1)
		}
	}
	return objs, nil
}

// SetsToJSON stores sets as [[6,4],...].
func SetsToJSON(sets []SetScore) (json.RawMessage, error) {
	pairs := make([][]int, len(sets))
	for i, s := range sets {
		pairs[i] = []int{s.Side1, s.Side2}
	}
	return json.Marshal(pairs)
}
