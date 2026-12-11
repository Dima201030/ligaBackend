package teams

// SetScore is the minimal set shape needed to break a tie.
type SetScore struct {
	Side1 int `json:"side1"`
	Side2 int `json:"side2"`
}

// RubberState is the scoring state of one mini-match.
type RubberState struct {
	Status     string
	WinnerSide int16
	Sets       []SetScore
}

// TieState is the derived score of a team meeting.
type TieState struct {
	HomePoints int
	AwayPoints int
	HomeGames  int
	AwayGames  int
	HomeSets   int
	AwaySets   int
	WinnerSide int16 // 0 = no winner yet or a draw
	Completed  bool
	Draw       bool
}

// Evaluate derives the tie score from its rubbers. Points are mini-matches
// won, never entered by hand.
func Evaluate(cfg Config, rubbers []RubberState) TieState {
	var st TieState
	finished := 0
	for _, r := range rubbers {
		if !rubberFinished(r.Status) {
			continue
		}
		finished++
		switch r.WinnerSide {
		case 1:
			st.HomePoints++
		case 2:
			st.AwayPoints++
		}
		for _, set := range r.Sets {
			st.HomeGames += set.Side1
			st.AwayGames += set.Side2
			if set.Side1 > set.Side2 {
				st.HomeSets++
			} else if set.Side2 > set.Side1 {
				st.AwaySets++
			}
		}
	}
	if len(rubbers) == 0 {
		return st
	}

	target := cfg.WinTarget
	if target > 0 && (st.HomePoints >= target || st.AwayPoints >= target) {
		st.Completed = true
		if st.HomePoints > st.AwayPoints {
			st.WinnerSide = 1
		} else {
			st.WinnerSide = 2
		}
		return st
	}
	if finished < len(rubbers) {
		return st
	}

	st.Completed = true
	switch {
	case st.HomePoints > st.AwayPoints:
		st.WinnerSide = 1
	case st.AwayPoints > st.HomePoints:
		st.WinnerSide = 2
	default:
		if cfg.AllowDraw {
			st.Draw = true
			return st
		}
		home, away := st.HomeGames, st.AwayGames
		if cfg.Tiebreak == "sets" {
			home, away = st.HomeSets, st.AwaySets
		}
		switch {
		case home > away:
			st.WinnerSide = 1
		case away > home:
			st.WinnerSide = 2
		default:
			// Everything is level: a draw is the only honest result.
			st.Draw = true
		}
	}
	return st
}

func rubberFinished(status string) bool {
	switch status {
	case "completed", "walkover", "bye":
		return true
	default:
		return false
	}
}
