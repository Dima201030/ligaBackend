package matches_test

import (
	"testing"

	"github.com/Dima201030/ligaBackend/internal/matches"
)

func TestValidateScoreTwoNil(t *testing.T) {
	winner, text, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 6, Side2: 4},
		{Side1: 6, Side2: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 || text != "6:4, 6:3" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
}

func TestValidateScoreThreeSets(t *testing.T) {
	winner, _, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 6, Side2: 4},
		{Side1: 3, Side2: 6},
		{Side1: 10, Side2: 7},
	})
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 {
		t.Fatalf("winner=%d", winner)
	}
}

func TestValidateScoreBestOfOne(t *testing.T) {
	winner, text, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 6, Side2: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 || text != "6:4" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
}

func TestValidateScoreRejectsOneSetEach(t *testing.T) {
	_, _, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 6, Side2: 4},
		{Side1: 3, Side2: 6},
	})
	if err == nil {
		t.Fatal("expected error for unfinished best-of-3")
	}
}

func TestValidateScoreRejectsTieSet(t *testing.T) {
	_, _, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 6, Side2: 6},
		{Side1: 6, Side2: 4},
	})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestValidateScoreTiebreakSet(t *testing.T) {
	winner, text, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 7, Side2: 6},
		{Side1: 6, Side2: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 || text != "7:6, 6:4" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
}

func TestValidateScoreSide2WinsBestOfThree(t *testing.T) {
	winner, text, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 4, Side2: 6},
		{Side1: 7, Side2: 5},
		{Side1: 3, Side2: 6},
	})
	if err != nil {
		t.Fatal(err)
	}
	if winner != 2 {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
}

func TestValidateScoreRejectsOver99(t *testing.T) {
	_, _, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 100, Side2: 0},
	})
	if err == nil {
		t.Fatal("expected error for score > 99")
	}
}

func TestValidateScorePlayToFour(t *testing.T) {
	winner, text, err := matches.ValidateAndDecideWinnerWithRules(
		[]matches.SetScore{{Side1: 4, Side2: 2}},
		matches.ScoreRules{GameTarget: 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 || text != "4:2" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
}

func TestValidateScorePlayToFourRejectsIncomplete(t *testing.T) {
	_, _, err := matches.ValidateAndDecideWinnerWithRules(
		[]matches.SetScore{{Side1: 3, Side2: 1}},
		matches.ScoreRules{GameTarget: 4},
	)
	if err == nil {
		t.Fatal("expected error for unfinished short set")
	}
}

func TestValidateScorePlayToFourAcceptsOvershoot(t *testing.T) {
	// Regulation to 4, but players finished a full set 6:4 — must still accept.
	winner, text, err := matches.ValidateAndDecideWinnerWithRules(
		[]matches.SetScore{{Side1: 6, Side2: 4}},
		matches.ScoreRules{GameTarget: 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 || text != "6:4" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
	winner, text, err = matches.ValidateAndDecideWinnerWithRules(
		[]matches.SetScore{{Side1: 5, Side2: 3}},
		matches.ScoreRules{GameTarget: 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 || text != "5:3" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
}

func TestValidateScoreFullSetStillRejectsShortWithoutTarget(t *testing.T) {
	_, _, err := matches.ValidateAndDecideWinner([]matches.SetScore{
		{Side1: 4, Side2: 2},
	})
	if err == nil {
		t.Fatal("expected error for short set under full-set rules")
	}
}

func TestValidateScoreRejectsSixFiveByDefault(t *testing.T) {
	for _, set := range []matches.SetScore{{Side1: 6, Side2: 5}, {Side1: 5, Side2: 6}} {
		if _, _, err := matches.ValidateAndDecideWinner([]matches.SetScore{set}); err == nil {
			t.Fatalf("expected error for %d:%d under full-set rules", set.Side1, set.Side2)
		}
	}
}

func TestValidateScoreAcceptsSixFiveWhenAllowed(t *testing.T) {
	rules := matches.ScoreRules{AllowSixFive: true}
	winner, text, err := matches.ValidateAndDecideWinnerWithRules(
		[]matches.SetScore{{Side1: 6, Side2: 5}},
		rules,
	)
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 || text != "6:5" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
	winner, text, err = matches.ValidateAndDecideWinnerWithRules(
		[]matches.SetScore{{Side1: 5, Side2: 6}},
		rules,
	)
	if err != nil {
		t.Fatal(err)
	}
	if winner != 2 || text != "5:6" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
	if _, _, err := matches.ValidateAndDecideWinnerWithRules(
		[]matches.SetScore{{Side1: 5, Side2: 5}},
		rules,
	); err == nil {
		t.Fatal("expected error for unfinished 5:5")
	}
	winner, text, err = matches.ValidateAndDecideWinnerWithRules(
		[]matches.SetScore{{Side1: 7, Side2: 5}},
		rules,
	)
	if err != nil {
		t.Fatal(err)
	}
	if winner != 1 || text != "7:5" {
		t.Fatalf("winner=%d text=%q", winner, text)
	}
}
