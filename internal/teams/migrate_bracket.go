package teams

import (
	"fmt"
	"strings"
)

// BracketMatch is a draft individual-bracket mini-match to fold into a team tie.
type BracketMatch struct {
	MatchID       string
	BracketKey    string
	RoundLabel    string
	Position      int
	IsBye         bool
	Status        string
	HomePlayerID  string
	HomePartnerID string
	AwayPlayerID  string
	AwayPartnerID string
	HomeLabel     string
	AwayLabel     string
}

// MigratedRubber is one planned team rubber after migration.
type MigratedRubber struct {
	Position      int
	Kind          string
	Label         string
	MatchID       string
	HomePlayerID  string
	HomePartnerID string
	AwayPlayerID  string
	AwayPartnerID string
}

// MigrationPlan describes how a draft bracket becomes one team meeting.
type MigrationPlan struct {
	Rubbers    []MigratedRubber
	Config     Config
	SkippedBye int
	Warnings   []string
}

// PlanBracketMigration converts draft bracket matches into rubber slots.
// Bye rows are skipped. Kind is doubles when either side has a partner.
func PlanBracketMigration(base Config, matches []BracketMatch) (MigrationPlan, error) {
	plan := MigrationPlan{Config: base, Warnings: []string{}}
	if len(matches) == 0 {
		return plan, fmt.Errorf("нет матчей для переноса")
	}
	rubbers := make([]MigratedRubber, 0, len(matches))
	singles, doubles := 0, 0
	for _, m := range matches {
		if m.IsBye {
			plan.SkippedBye++
			continue
		}
		kind := "singles"
		if strings.TrimSpace(m.HomePartnerID) != "" || strings.TrimSpace(m.AwayPartnerID) != "" {
			kind = "doubles"
			doubles++
		} else {
			singles++
		}
		label := strings.TrimSpace(m.RoundLabel)
		if label == "" {
			if kind == "doubles" {
				label = fmt.Sprintf("Пара %d", doubles)
			} else {
				label = fmt.Sprintf("Одиночка %d", singles)
			}
		}
		if strings.TrimSpace(m.HomePlayerID) == "" && strings.TrimSpace(m.AwayPlayerID) == "" {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("матч %s без игроков — слот создастся пустым", m.MatchID))
		}
		rubbers = append(rubbers, MigratedRubber{
			Position:      len(rubbers) + 1,
			Kind:          kind,
			Label:         label,
			MatchID:       m.MatchID,
			HomePlayerID:  strings.TrimSpace(m.HomePlayerID),
			HomePartnerID: strings.TrimSpace(m.HomePartnerID),
			AwayPlayerID:  strings.TrimSpace(m.AwayPlayerID),
			AwayPartnerID: strings.TrimSpace(m.AwayPartnerID),
		})
	}
	if len(rubbers) == 0 {
		return plan, fmt.Errorf("после пропуска bye не осталось мини-матчей")
	}
	if len(rubbers) > MaxRubbersPerTie {
		return plan, fmt.Errorf("слишком много мини-матчей: %d (лимит %d)", len(rubbers), MaxRubbersPerTie)
	}
	cfg := base
	cfg.Rubbers = make([]Rubber, 0, len(rubbers))
	for _, r := range rubbers {
		cfg.Rubbers = append(cfg.Rubbers, Rubber{Kind: r.Kind, Label: r.Label})
	}
	cfg.WinTarget = 0 // play every migrated rubber
	if cfg.PlayerCanPlayMultiple && cfg.MaxRubbersPerPlayer < len(cfg.Rubbers) {
		// Keep existing rotation limit unless it is below 1.
		if cfg.MaxRubbersPerPlayer < 1 {
			cfg.MaxRubbersPerPlayer = 1
		}
	}
	normalizeConfig(&cfg)
	if err := validateConfig(cfg); err != nil {
		// Roster limits may be too tight for a long free-form meeting: loosen max.
		need := cfg.MinPlayersToField()
		if need > cfg.RosterMax {
			cfg.RosterMax = need
			if cfg.RosterMax > 30 {
				cfg.RosterMax = 30
			}
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("roster_max поднят до %d под состав встречи", cfg.RosterMax))
		}
		if cfg.MaxRubbersPerPlayer > len(cfg.Rubbers) {
			cfg.MaxRubbersPerPlayer = len(cfg.Rubbers)
		}
		normalizeConfig(&cfg)
		if err := validateConfig(cfg); err != nil {
			return plan, err
		}
	}
	plan.Config = cfg
	plan.Rubbers = rubbers
	return plan, nil
}
