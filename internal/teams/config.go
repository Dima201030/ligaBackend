// Package teams implements the team-tournament domain: match regulations,
// team ties and mini-matches (rubbers).
//
// A team tie is two teams playing a regulation set of singles and doubles
// rubbers. Each rubber is stored as a regular match, so scheduling, scoring
// and Elo reuse the existing match pipeline.
package teams

import (
	"encoding/json"
	"fmt"
	"strings"
)

// MaxRubbersPerTie is a safety ceiling for organizer-configured mini-matches.
// Organizers freely choose singles/doubles counts; this only blocks runaway payloads.
const MaxRubbersPerTie = 32

// Rubber is one mini-match template inside a team tie.
type Rubber struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// Config is the per-tournament regulation for team ties.
//
// RosterMin and RosterMax are independent per-team bounds: opposing teams may
// have different headcounts as long as each stays in [RosterMin, RosterMax]
// and can fill the rubber template under MaxRubbersPerPlayer.
//
// MaxRubbersPerPlayer is a soft regulation hint for MinPlayersToField and
// rating suggestions. Lineup/pairings saves do not enforce it: organizers may
// place a player in any number of mini-matches.
type Config struct {
	RosterMin             int      `json:"roster_min"`
	RosterMax             int      `json:"roster_max"`
	Rubbers               []Rubber `json:"rubbers"`
	WinTarget             int      `json:"win_target"` // 0 = play every rubber
	AllowDraw             bool     `json:"allow_draw"`
	Tiebreak              string   `json:"tiebreak"`    // games | sets | none
	LineupMode            string   `json:"lineup_mode"` // blind | open
	PlayerCanPlayMultiple bool     `json:"player_can_play_multiple"`
	MaxRubbersPerPlayer   int      `json:"max_rubbers_per_player"`
	// GameTarget is games needed to win one mini-match set.
	// 0 = full tennis set (6 with margin / 7-5 / 7-6).
	// N > 0 = play to N (e.g. 4). Scores that overshoot the target stay valid.
	GameTarget int `json:"game_target"`
}

// DefaultConfig returns the Kaliningrad default: two singles and one pair,
// first to two rubbers, blind lineups. Three players are enough: one of them
// plays a single and the pair.
func DefaultConfig() Config {
	return Config{
		RosterMin: 3,
		RosterMax: 8,
		Rubbers: []Rubber{
			{Kind: "singles", Label: "Одиночка 1"},
			{Kind: "singles", Label: "Одиночка 2"},
			{Kind: "doubles", Label: "Пара"},
		},
		WinTarget:             2,
		AllowDraw:             false,
		Tiebreak:              "games",
		LineupMode:            "blind",
		PlayerCanPlayMultiple: true,
		MaxRubbersPerPlayer:   2,
		GameTarget:            0,
	}
}

// ConfigFromCounts builds a regulation from singles/doubles counts.
// Compatible with organizer UIs that expose counters instead of a rubber list
// (sibling work removing the hard-9 mini-match ceiling).
func ConfigFromCounts(singles, doubles int) Config {
	cfg := DefaultConfig()
	rubbers := make([]Rubber, 0, singles+doubles)
	for i := 0; i < singles; i++ {
		rubbers = append(rubbers, Rubber{Kind: "singles", Label: fmt.Sprintf("Одиночка %d", i+1)})
	}
	for i := 0; i < doubles; i++ {
		rubbers = append(rubbers, Rubber{Kind: "doubles", Label: fmt.Sprintf("Пара %d", i+1)})
	}
	cfg.Rubbers = rubbers
	if len(rubbers) > 0 {
		cfg.WinTarget = len(rubbers)/2 + 1
		if cfg.WinTarget > len(rubbers) {
			cfg.WinTarget = len(rubbers)
		}
	}
	return cfg
}

// RequiredPlayers counts the roster slots needed by the rubber template when
// no player may appear twice.
func (c Config) RequiredPlayers() int {
	n := 0
	for _, r := range c.Rubbers {
		if r.Kind == "doubles" {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// MinPlayersToField is the smallest distinct roster that can fill the lineup
// under the current rotation limit.
func (c Config) MinPlayersToField() int {
	slots := c.RequiredPlayers()
	perPlayer := 1
	if c.PlayerCanPlayMultiple {
		perPlayer = c.MaxRubbersPerPlayer
		if perPlayer < 1 {
			perPlayer = 1
		}
	}
	need := (slots + perPlayer - 1) / perPlayer
	for _, r := range c.Rubbers {
		if r.Kind == "doubles" {
			if need < 2 {
				need = 2
			}
			break
		}
	}
	if need < 1 {
		need = 1
	}
	return need
}

// MinRoster is the per-team roster floor enforced when a draw is generated.
// It is not a requirement that all teams share the same headcount.
func (c Config) MinRoster() int {
	need := c.MinPlayersToField()
	if c.RosterMin > need {
		need = c.RosterMin
	}
	return need
}

// ResolveWinTarget returns the number of rubbers needed to win the tie.
func (c Config) ResolveWinTarget() int {
	if c.WinTarget > 0 && c.WinTarget <= len(c.Rubbers) {
		return c.WinTarget
	}
	return len(c.Rubbers)/2 + 1
}

// RubberLabel returns the display label for the rubber at position i.
func (c Config) RubberLabel(i int) string {
	if i < 0 || i >= len(c.Rubbers) {
		return ""
	}
	if label := strings.TrimSpace(c.Rubbers[i].Label); label != "" {
		return label
	}
	if c.Rubbers[i].Kind == "doubles" {
		return fmt.Sprintf("Пара %d", i+1)
	}
	return fmt.Sprintf("Одиночка %d", i+1)
}

// NextRubberLabel builds the next auto label for kind among existing rubbers.
func (c Config) NextRubberLabel(kind string) string {
	n := 0
	for _, r := range c.Rubbers {
		if r.Kind == kind {
			n++
		}
	}
	if kind == "doubles" {
		return fmt.Sprintf("Пара %d", n+1)
	}
	return fmt.Sprintf("Одиночка %d", n+1)
}

// AppendRubber returns a copy of cfg with one mini-match added.
// If early win_target would ignore the new rubber, win_target becomes 0 (play all).
func AppendRubber(cfg Config, kind, label string) (Config, error) {
	kind = strings.TrimSpace(kind)
	if kind != "singles" && kind != "doubles" {
		return Config{}, fmt.Errorf("мини-матч должен быть одиночным или парным")
	}
	if len(cfg.Rubbers) >= MaxRubbersPerTie {
		return Config{}, fmt.Errorf("в одной встрече может быть не больше %d мини-матчей", MaxRubbersPerTie)
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = cfg.NextRubberLabel(kind)
	}
	out := cfg
	out.Rubbers = append(append([]Rubber{}, cfg.Rubbers...), Rubber{Kind: kind, Label: label})
	if out.WinTarget > 0 {
		// Mid-meeting add must keep the new rubber decisive: play every mini-match.
		out.WinTarget = 0
	}
	if out.MaxRubbersPerPlayer > len(out.Rubbers) {
		out.MaxRubbersPerPlayer = len(out.Rubbers)
	}
	if out.PlayerCanPlayMultiple && out.MaxRubbersPerPlayer < 1 {
		out.MaxRubbersPerPlayer = 1
	}
	normalizeConfig(&out)
	if err := validateConfig(out); err != nil {
		need := out.MinPlayersToField()
		if need > out.RosterMax && need <= 30 {
			out.RosterMax = need
			normalizeConfig(&out)
			if err := validateConfig(out); err != nil {
				return Config{}, err
			}
			return out, nil
		}
		return Config{}, err
	}
	return out, nil
}

// ParseConfig decodes and validates the JSON stored in tournaments.team_config.
// An empty object means the default regulation.
func ParseConfig(raw []byte) (Config, error) {
	if len(strings.TrimSpace(string(raw))) == 0 || strings.TrimSpace(string(raw)) == "{}" {
		return DefaultConfig(), nil
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("некорректный регламент командной встречи")
	}
	normalizeConfig(&cfg)
	if err := validateConfig(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func normalizeConfig(c *Config) {
	if c.RosterMin == 0 {
		c.RosterMin = 2
	}
	if c.RosterMax == 0 {
		c.RosterMax = 12
	}
	if c.Tiebreak == "" {
		c.Tiebreak = "games"
	}
	if c.LineupMode == "" {
		c.LineupMode = "blind"
	}
	if c.MaxRubbersPerPlayer <= 0 {
		c.MaxRubbersPerPlayer = 1
	}
	if !c.PlayerCanPlayMultiple {
		c.MaxRubbersPerPlayer = 1
	}
	for i := range c.Rubbers {
		c.Rubbers[i].Kind = strings.TrimSpace(c.Rubbers[i].Kind)
		c.Rubbers[i].Label = strings.TrimSpace(c.Rubbers[i].Label)
	}
}

func validateConfig(c Config) error {
	if len(c.Rubbers) == 0 {
		return fmt.Errorf("добавьте хотя бы один мини-матч")
	}
	if len(c.Rubbers) > MaxRubbersPerTie {
		return fmt.Errorf("в одной встрече может быть не больше %d мини-матчей", MaxRubbersPerTie)
	}
	for _, r := range c.Rubbers {
		if r.Kind != "singles" && r.Kind != "doubles" {
			return fmt.Errorf("мини-матч должен быть одиночным или парным")
		}
	}
	if c.RosterMin < 1 {
		return fmt.Errorf("минимальный состав должен быть не меньше одного игрока")
	}
	if c.RosterMax < c.RosterMin {
		return fmt.Errorf("максимальный состав не может быть меньше минимального")
	}
	if c.RosterMax > 30 {
		return fmt.Errorf("максимальный состав — не больше 30 игроков")
	}
	if c.MinPlayersToField() > c.RosterMax {
		return fmt.Errorf("для такого набора мини-матчей нужно минимум %d игроков", c.MinPlayersToField())
	}
	if c.WinTarget < 0 || c.WinTarget > len(c.Rubbers) {
		return fmt.Errorf("порог победы должен быть от 1 до %d мини-матчей", len(c.Rubbers))
	}
	if c.Rubbers[len(c.Rubbers)-1].Kind == "doubles" && c.WinTarget == len(c.Rubbers) && c.WinTarget > 1 {
		// Not a hard error: a full-distance regulation is legal.
	}
	switch c.Tiebreak {
	case "games", "sets", "none":
	default:
		return fmt.Errorf("разрешение ничьей должно быть games, sets или none")
	}
	switch c.LineupMode {
	case "blind", "open":
	default:
		return fmt.Errorf("режим расстановки должен быть blind или open")
	}
	if c.WinTarget == 0 && !c.AllowDraw && c.Tiebreak == "none" {
		return fmt.Errorf("если ничья запрещена, укажите tiebreak games или sets")
	}
	if c.MaxRubbersPerPlayer < 1 || c.MaxRubbersPerPlayer > len(c.Rubbers) {
		return fmt.Errorf("ограничение мини-матчей на игрока — от 1 до %d", len(c.Rubbers))
	}
	if c.GameTarget < 0 || c.GameTarget > 99 {
		return fmt.Errorf("порог геймов должен быть от 0 (полный сет) до 99")
	}
	return nil
}
