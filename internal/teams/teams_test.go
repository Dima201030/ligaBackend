package teams

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDefaultConfigIsValid(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{}`))
	if err != nil {
		t.Fatalf("default config: %v", err)
	}
	if len(cfg.Rubbers) != 3 {
		t.Fatalf("rubbers = %d, want 3", len(cfg.Rubbers))
	}
	if cfg.ResolveWinTarget() != 2 {
		t.Fatalf("target = %d, want 2", cfg.ResolveWinTarget())
	}
	if cfg.RequiredPlayers() != 4 {
		t.Fatalf("required = %d, want 4", cfg.RequiredPlayers())
	}
	if cfg.MinPlayersToField() != 2 {
		t.Fatalf("min to field = %d, want 2", cfg.MinPlayersToField())
	}
	if cfg.MinRoster() != 3 {
		t.Fatalf("min roster = %d, want 3", cfg.MinRoster())
	}
	if !cfg.PlayerCanPlayMultiple || cfg.MaxRubbersPerPlayer < 2 {
		t.Fatalf("default must allow 3-player rosters: multiple=%v max=%d", cfg.PlayerCanPlayMultiple, cfg.MaxRubbersPerPlayer)
	}
}

func TestMinPlayersToFieldWithoutRotation(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{
		"roster_min": 3, "roster_max": 8,
		"rubbers": [{"kind":"singles"},{"kind":"singles"},{"kind":"doubles"}],
		"win_target": 2, "allow_draw": false, "tiebreak": "games",
		"lineup_mode": "blind", "player_can_play_multiple": false,
		"max_rubbers_per_player": 1
	}`))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if cfg.MinPlayersToField() != 4 {
		t.Fatalf("min to field = %d, want 4", cfg.MinPlayersToField())
	}
	if cfg.MinRoster() != 4 {
		t.Fatalf("min roster = %d, want 4", cfg.MinRoster())
	}
}

func TestParseConfigRejectsBadTemplates(t *testing.T) {
	cases := []string{
		`{"rubbers":[]}`,
		`{"rubbers":[{"kind":"mixed"}]}`,
		`{"rubbers":[{"kind":"singles"}],"roster_min":4,"roster_max":2}`,
		`{"rubbers":[{"kind":"singles"},{"kind":"doubles"}],"roster_max":2}`,
		`{"rubbers":[{"kind":"singles"}],"win_target":3}`,
		`{"rubbers":[{"kind":"singles"}],"tiebreak":"coin"}`,
		`{"rubbers":[{"kind":"singles"}],"lineup_mode":"secret"}`,
	}
	for _, raw := range cases {
		if _, err := ParseConfig([]byte(raw)); err == nil {
			t.Fatalf("expected error for %s", raw)
		}
	}
}

func TestPlanBracketMigration(t *testing.T) {
	plan, err := PlanBracketMigration(DefaultConfig(), []BracketMatch{
		{MatchID: "m1", RoundLabel: "Пара 1", HomePlayerID: "a", HomePartnerID: "b", AwayPlayerID: "c", AwayPartnerID: "d"},
		{MatchID: "m2", IsBye: true},
		{MatchID: "m3", RoundLabel: "Одиночка 1", HomePlayerID: "a", AwayPlayerID: "c"},
	})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Rubbers) != 2 || plan.SkippedBye != 1 {
		t.Fatalf("rubbers=%d bye=%d", len(plan.Rubbers), plan.SkippedBye)
	}
	if plan.Rubbers[0].Kind != "doubles" || plan.Rubbers[1].Kind != "singles" {
		t.Fatalf("kinds = %s,%s", plan.Rubbers[0].Kind, plan.Rubbers[1].Kind)
	}
	if plan.Config.WinTarget != 0 {
		t.Fatalf("win_target = %d", plan.Config.WinTarget)
	}
}

func TestAppendRubberMidMeeting(t *testing.T) {
	cfg := DefaultConfig()
	cfg.WinTarget = 2
	next, err := AppendRubber(cfg, "doubles", "")
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if len(next.Rubbers) != 4 {
		t.Fatalf("rubbers = %d, want 4", len(next.Rubbers))
	}
	if next.Rubbers[3].Kind != "doubles" || next.Rubbers[3].Label != "Пара 2" {
		t.Fatalf("new rubber = %+v", next.Rubbers[3])
	}
	if next.WinTarget != 0 {
		t.Fatalf("win_target = %d, want 0 so new rubber stays decisive", next.WinTarget)
	}
	next, err = AppendRubber(next, "singles", "Тай-брейк")
	if err != nil {
		t.Fatalf("append singles: %v", err)
	}
	if next.Rubbers[4].Label != "Тай-брейк" {
		t.Fatalf("label = %q", next.Rubbers[4].Label)
	}
}

func TestParseConfigAllRubbersAllowed(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{
		"roster_min": 4, "roster_max": 6,
		"rubbers": [{"kind":"singles"},{"kind":"doubles"},{"kind":"doubles"}],
		"win_target": 0, "allow_draw": false, "tiebreak": "games",
		"lineup_mode": "open", "max_rubbers_per_player": 1
	}`))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if cfg.WinTarget != 0 {
		t.Fatalf("win_target = %d, want 0", cfg.WinTarget)
	}
	if cfg.RubberLabel(2) != "Пара 3" {
		t.Fatalf("label = %q", cfg.RubberLabel(2))
	}
}

func TestParseConfigRubberCountEdges(t *testing.T) {
	if _, err := ParseConfig([]byte(`{"rubbers":[]}`)); err == nil {
		t.Fatal("expected error for 0 rubbers")
	}

	one, err := ParseConfig([]byte(`{
		"roster_min": 1, "roster_max": 4,
		"rubbers": [{"kind":"singles","label":"Одиночка"}],
		"win_target": 1, "allow_draw": false, "tiebreak": "games",
		"lineup_mode": "blind", "max_rubbers_per_player": 1
	}`))
	if err != nil {
		t.Fatalf("1 rubber: %v", err)
	}
	if len(one.Rubbers) != 1 {
		t.Fatalf("rubbers = %d, want 1", len(one.Rubbers))
	}

	tenJSON := `{"roster_min":2,"roster_max":16,"rubbers":[`
	for i := 0; i < 10; i++ {
		if i > 0 {
			tenJSON += ","
		}
		kind := "singles"
		if i%3 == 2 {
			kind = "doubles"
		}
		tenJSON += `{"kind":"` + kind + `"}`
	}
	tenJSON += `],"win_target":0,"allow_draw":false,"tiebreak":"games","lineup_mode":"open","player_can_play_multiple":true,"max_rubbers_per_player":3}`
	ten, err := ParseConfig([]byte(tenJSON))
	if err != nil {
		t.Fatalf("10 rubbers: %v", err)
	}
	if len(ten.Rubbers) != 10 {
		t.Fatalf("rubbers = %d, want 10", len(ten.Rubbers))
	}

	tooMany := `{"roster_min":2,"roster_max":30,"rubbers":[`
	for i := 0; i < MaxRubbersPerTie+1; i++ {
		if i > 0 {
			tooMany += ","
		}
		tooMany += `{"kind":"singles"}`
	}
	tooMany += `],"win_target":0,"allow_draw":true,"tiebreak":"none","lineup_mode":"open","player_can_play_multiple":true,"max_rubbers_per_player":4}`
	if _, err := ParseConfig([]byte(tooMany)); err == nil {
		t.Fatalf("expected error for %d rubbers", MaxRubbersPerTie+1)
	}
}

func TestOlympicByesAdvance(t *testing.T) {
	five := []Entry{
		{TeamID: "a", Name: "A", Seed: intPtr(1)},
		{TeamID: "b", Name: "B", Seed: intPtr(2)},
		{TeamID: "c", Name: "C", Seed: intPtr(3)},
		{TeamID: "d", Name: "D", Seed: intPtr(4)},
		{TeamID: "e", Name: "E", Seed: intPtr(5)},
	}
	ties := GenerateOlympic(five, false)
	// 5 teams in a size-8 draw: one real first-round tie, 2 semis, 1 final.
	// The three bye pairings are dropped and their teams advance.
	if len(ties) != 4 {
		t.Fatalf("ties = %d, want 4", len(ties))
	}
	first := ties[0]
	if first.Home == nil || first.Away == nil {
		t.Fatalf("first tie must be a real pairing: %+v", first)
	}
	var semis int
	for _, tie := range ties {
		if tie.RoundIndex == 1 {
			semis++
		}
	}
	if semis != 2 {
		t.Fatalf("semis = %d, want 2", semis)
	}
}

func TestRoundRobinBalanced(t *testing.T) {
	entries := []Entry{
		{TeamID: "a", Name: "A", Seed: intPtr(1)},
		{TeamID: "b", Name: "B", Seed: intPtr(2)},
		{TeamID: "c", Name: "C", Seed: intPtr(3)},
		{TeamID: "d", Name: "D", Seed: intPtr(4)},
	}
	ties := GenerateRoundRobin(entries)
	if len(ties) != 6 {
		t.Fatalf("ties = %d, want 6", len(ties))
	}
	seen := map[string]int{}
	for _, tie := range ties {
		seen[tie.Home.TeamID+"-"+tie.Away.TeamID]++
	}
	for pair, n := range seen {
		if n != 1 {
			t.Fatalf("pair %s appears %d times", pair, n)
		}
	}
}

func TestEvaluateTargetReachedEarly(t *testing.T) {
	cfg := DefaultConfig()
	st := Evaluate(cfg, []RubberState{
		{Status: "completed", WinnerSide: 1, Sets: []SetScore{{6, 3}, {6, 4}}},
		{Status: "completed", WinnerSide: 1, Sets: []SetScore{{6, 2}, {6, 4}}},
		{Status: "scheduled"},
	})
	if !st.Completed || st.WinnerSide != 1 {
		t.Fatalf("state = %+v", st)
	}
	if st.HomePoints != 2 || st.AwayPoints != 0 {
		t.Fatalf("points = %d:%d", st.HomePoints, st.AwayPoints)
	}
}

func TestEvaluateFullDistanceGamesTiebreak(t *testing.T) {
	cfg := DefaultConfig()
	cfg.WinTarget = 0
	cfg.AllowDraw = false
	st := Evaluate(cfg, []RubberState{
		{Status: "completed", WinnerSide: 1, Sets: []SetScore{{6, 4}, {3, 6}, {10, 8}}},
		{Status: "completed", WinnerSide: 2, Sets: []SetScore{{4, 6}, {6, 3}, {8, 10}}},
	})
	if !st.Completed || st.WinnerSide != 0 || !st.Draw {
		t.Fatalf("state = %+v", st)
	}
	if st.HomeGames != 37 || st.AwayGames != 37 {
		t.Fatalf("games = %d:%d", st.HomeGames, st.AwayGames)
	}
}

func TestConfigFromCounts(t *testing.T) {
	cfg := ConfigFromCounts(2, 1)
	if len(cfg.Rubbers) != 3 {
		t.Fatalf("rubbers = %d, want 3", len(cfg.Rubbers))
	}
	if cfg.Rubbers[0].Kind != "singles" || cfg.Rubbers[2].Kind != "doubles" {
		t.Fatalf("kinds = %+v", cfg.Rubbers)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseConfig(raw); err != nil {
		t.Fatalf("parse: %v", err)
	}
}

func TestCheckSaveAppearanceLimitsUnlimited(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRubbersPerPlayer = 2
	used := map[string]int{
		"player-home": 9,
		"player-away": 7,
	}
	if err := CheckSaveAppearanceLimits(cfg, used); err != nil {
		t.Fatalf("save must not cap appearances: %v", err)
	}
}

func TestSuggestionAppearanceLimitAllowsFullMeeting(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRubbersPerPlayer = 1
	cfg.PlayerCanPlayMultiple = true
	if got := SuggestionAppearanceLimit(cfg, 5); got != 5 {
		t.Fatalf("limit = %d, want 5", got)
	}
	cfg.PlayerCanPlayMultiple = false
	if got := SuggestionAppearanceLimit(cfg, 5); got != 1 {
		t.Fatalf("limit = %d, want 1", got)
	}
}

func TestSuggestPairingsReusesBeyondConfigMax(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRubbersPerPlayer = 1
	cfg.PlayerCanPlayMultiple = true
	cfg.Rubbers = []Rubber{
		{Kind: "singles", Label: "О1"},
		{Kind: "singles", Label: "О2"},
		{Kind: "singles", Label: "О3"},
		{Kind: "singles", Label: "О4"},
	}
	home := []RatedPlayer{
		{PlayerID: "h1", Rating: 1600},
		{PlayerID: "h2", Rating: 1500},
	}
	away := []RatedPlayer{
		{PlayerID: "a1", Rating: 1580},
		{PlayerID: "a2", Rating: 1480},
	}
	out, err := SuggestPairings(cfg, home, away)
	if err != nil {
		t.Fatalf("must reuse players beyond max_rubbers_per_player=1: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("len = %d, want 4", len(out))
	}
	homeCount := map[string]int{}
	for _, r := range out {
		homeCount[r.HomePlayerID]++
	}
	if homeCount["h1"] < 2 {
		t.Fatalf("expected h1 reuse, got %v", homeCount)
	}
}

func TestSuggestPairingsInterTeam(t *testing.T) {
	cfg := DefaultConfig()
	home := []RatedPlayer{
		{PlayerID: "h1", Rating: 1600},
		{PlayerID: "h2", Rating: 1500},
		{PlayerID: "h3", Rating: 1400},
	}
	away := []RatedPlayer{
		{PlayerID: "a1", Rating: 1580},
		{PlayerID: "a2", Rating: 1480},
		{PlayerID: "a3", Rating: 1380},
	}
	out, err := SuggestPairings(cfg, home, away)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 {
		t.Fatalf("len = %d", len(out))
	}
	if out[0].HomePlayerID != "h1" || out[0].AwayPlayerID != "a1" {
		t.Fatalf("first singles = %+v", out[0])
	}
	if out[2].HomePartnerID == "" || out[2].AwayPartnerID == "" {
		t.Fatalf("doubles incomplete: %+v", out[2])
	}
	for _, r := range out {
		for _, id := range []string{r.HomePlayerID, r.HomePartnerID} {
			if id != "" && strings.HasPrefix(id, "a") {
				t.Fatalf("home side got away player: %+v", r)
			}
		}
		for _, id := range []string{r.AwayPlayerID, r.AwayPartnerID} {
			if id != "" && strings.HasPrefix(id, "h") {
				t.Fatalf("away side got home player: %+v", r)
			}
		}
	}
}

func TestSuggestPairingsUnequalRosters(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.MinRoster() != 3 {
		t.Fatalf("min roster = %d, want 3", cfg.MinRoster())
	}
	home := []RatedPlayer{
		{PlayerID: "h1", Rating: 1600},
		{PlayerID: "h2", Rating: 1500},
		{PlayerID: "h3", Rating: 1400},
	}
	away := []RatedPlayer{
		{PlayerID: "a1", Rating: 1700},
		{PlayerID: "a2", Rating: 1600},
		{PlayerID: "a3", Rating: 1500},
		{PlayerID: "a4", Rating: 1400},
		{PlayerID: "a5", Rating: 1300},
	}
	if len(home) == len(away) {
		t.Fatal("fixture must use unequal headcounts")
	}
	if len(home) < cfg.MinRoster() || len(away) < cfg.MinRoster() {
		t.Fatal("both sides must clear the shared floor")
	}
	if len(home) > cfg.RosterMax || len(away) > cfg.RosterMax {
		t.Fatal("both sides must stay under roster_max")
	}
	out, err := SuggestPairings(cfg, home, away)
	if err != nil {
		t.Fatalf("unequal 3v5 must succeed: %v", err)
	}
	if len(out) != len(cfg.Rubbers) {
		t.Fatalf("rubbers = %d, want %d", len(out), len(cfg.Rubbers))
	}
	for _, r := range out {
		for _, id := range []string{r.HomePlayerID, r.HomePartnerID} {
			if id != "" && strings.HasPrefix(id, "a") {
				t.Fatalf("home side got away player: %+v", r)
			}
		}
		for _, id := range []string{r.AwayPlayerID, r.AwayPartnerID} {
			if id != "" && strings.HasPrefix(id, "h") {
				t.Fatalf("away side got home player: %+v", r)
			}
		}
	}
}

func TestParseConfigGameTarget(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{
		"roster_min": 3, "roster_max": 8,
		"rubbers": [{"kind":"singles"},{"kind":"singles"},{"kind":"doubles"}],
		"win_target": 2, "allow_draw": false, "tiebreak": "games",
		"lineup_mode": "blind", "player_can_play_multiple": true,
		"max_rubbers_per_player": 2, "game_target": 4
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GameTarget != 4 {
		t.Fatalf("game_target = %d", cfg.GameTarget)
	}
}

func TestCoalesceSidePlayersPrefersRubberThenMatchSides(t *testing.T) {
	rubber := SidePlayers{PlayerID: "r1", PartnerID: "r2"}
	side := SidePlayers{PlayerID: "m1", PartnerID: "m2"}
	got := CoalesceSidePlayers(rubber, side)
	if got.PlayerID != "r1" || got.PartnerID != "r2" {
		t.Fatalf("prefer rubber: %+v", got)
	}

	got = CoalesceSidePlayers(SidePlayers{}, side)
	if got.PlayerID != "m1" || got.PartnerID != "m2" {
		t.Fatalf("fallback match_sides: %+v", got)
	}

	got = CoalesceSidePlayers(SidePlayers{PlayerID: "  ", PartnerID: "x"}, side)
	if got.PlayerID != "m1" || got.PartnerID != "m2" {
		t.Fatalf("blank rubber player falls back: %+v", got)
	}

	got = CoalesceSidePlayers(SidePlayers{}, SidePlayers{})
	if got.PlayerID != "" || got.PartnerID != "" {
		t.Fatalf("both empty: %+v", got)
	}
}

func intPtr(v int) *int { return &v }
