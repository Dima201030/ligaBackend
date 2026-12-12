// Command migrate-team-tie folds a draft individual bracket into one team meeting
// (team_tie + team_tie_rubbers + pairings) for a tournament.
//
// Usage (dry-run default):
//
//	DATABASE_URL=... go run ./cmd/migrate-team-tie \
//	  -tournament 8e0e5a8a-f4f9-4209-98d1-ce60efa80422
//
// Apply on Pi after merge (Mac SSH), only when dry-run result is not
// already_in_team_system / nothing_to_migrate:
//
//	ssh dima@91.223.89.199 'cd ~/ligaBackend && \
//	  DATABASE_URL="$(grep ^DATABASE_URL= .env | cut -d= -f2-)" \
//	  go run ./cmd/migrate-team-tie \
//	  -tournament 8e0e5a8a-f4f9-4209-98d1-ce60efa80422 -apply'
//
// Optional -home/-away team UUIDs when more than two teams exist.
// Kaliningrad dump 2026-12-13: already team_ties+9 rubbers → apply not needed.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/config"
	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/teams"
	"github.com/Dima201030/ligaBackend/internal/uuidx"
	"github.com/jackc/pgx/v5/pgtype"
)

func main() {
	tournamentID := flag.String("tournament", "8e0e5a8a-f4f9-4209-98d1-ce60efa80422", "tournament UUID")
	homeTeamID := flag.String("home", "", "home team UUID (optional if exactly two teams)")
	awayTeamID := flag.String("away", "", "away team UUID (optional if exactly two teams)")
	apply := flag.Bool("apply", false, "write changes (default: dry-run)")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ctx := context.Background()
	store, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer store.Close()

	id, err := uuidx.Parse(strings.TrimSpace(*tournamentID))
	if err != nil {
		log.Fatalf("tournament id: %v", err)
	}
	tour, err := store.Queries.GetTournamentByID(ctx, id)
	if err != nil {
		log.Fatalf("tournament: %v", err)
	}

	report := map[string]any{
		"tournament_id":   uuidString(tour.ID),
		"slug":            tour.Slug,
		"title":           tour.Title,
		"type":            string(tour.Type),
		"format":          string(tour.Format),
		"status":          string(tour.Status),
		"bracket_status":  string(tour.BracketStatus),
		"apply":           *apply,
		"dry_run":         !*apply,
	}

	teamCfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		teamCfg = teams.DefaultConfig()
		report["team_config_parse_error"] = err.Error()
	}
	report["team_config_before"] = teamCfg

	teamRows, err := store.Queries.ListTeamsByTournament(ctx, sqlc.ListTeamsByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		log.Fatalf("teams: %v", err)
	}
	active := make([]sqlc.Team, 0, len(teamRows))
	for _, t := range teamRows {
		if t.Status == "active" {
			active = append(active, t)
		}
	}
	report["teams"] = summarizeTeams(active)

	ties, err := store.Queries.ListTeamTiesByTournament(ctx, sqlc.ListTeamTiesByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		log.Fatalf("ties: %v", err)
	}
	report["existing_ties"] = len(ties)

	matches, err := store.Queries.ListMatchesByTournament(ctx, tour.ID)
	if err != nil {
		log.Fatalf("matches: %v", err)
	}
	sides, err := store.Queries.ListMatchSidesByTournament(ctx, tour.ID)
	if err != nil {
		log.Fatalf("sides: %v", err)
	}
	sidesByMatch := map[string][]sqlc.MatchSide{}
	for _, s := range sides {
		key := uuidString(s.MatchID)
		sidesByMatch[key] = append(sidesByMatch[key], s)
	}

	// Prefer non-team-stage draft matches. If none, take team-stage matches that
	// are not yet linked through team_tie_rubbers.
	linked := map[string]bool{}
	for _, tie := range ties {
		rubbers, err := store.Queries.ListTeamRubbersByTie(ctx, tie.ID)
		if err != nil {
			log.Fatalf("rubbers: %v", err)
		}
		for _, r := range rubbers {
			if r.MatchID.Valid {
				linked[uuidString(r.MatchID)] = true
			}
		}
	}

	draft := make([]teams.BracketMatch, 0, len(matches))
	for _, m := range matches {
		mid := uuidString(m.ID)
		if linked[mid] {
			continue
		}
		// Migrate individual-bracket drafts and orphan team-stage matches
		// that are not yet attached to team_tie_rubbers.
		bm := teams.BracketMatch{
			MatchID:    mid,
			BracketKey: m.BracketKey,
			RoundLabel: m.RoundLabel,
			Position:   int(m.Position),
			IsBye:      m.IsBye,
			Status:     string(m.Status),
		}
		for _, s := range sidesByMatch[mid] {
			label := ""
			if s.Label.Valid {
				label = s.Label.String
			}
			player, partner := "", ""
			if s.PlayerID.Valid {
				player = uuidString(s.PlayerID)
			}
			if s.PartnerID.Valid {
				partner = uuidString(s.PartnerID)
			}
			if s.Side == 1 {
				bm.HomePlayerID, bm.HomePartnerID, bm.HomeLabel = player, partner, label
			} else if s.Side == 2 {
				bm.AwayPlayerID, bm.AwayPartnerID, bm.AwayLabel = player, partner, label
			}
		}
		draft = append(draft, bm)
	}
	report["draft_matches"] = len(draft)
	report["linked_rubbers"] = len(linked)
	report["total_matches"] = len(matches)

	if len(draft) == 0 {
		if len(ties) > 0 && len(linked) > 0 {
			report["result"] = "already_in_team_system"
			report["hint"] = "team_ties + rubbers уже есть; пары назначаются через organizer UI / pairings API. migrate-team-tie -apply не нужен."
		} else {
			report["result"] = "nothing_to_migrate"
		}
		printJSON(report)
		return
	}

	plan, err := teams.PlanBracketMigration(teamCfg, draft)
	if err != nil {
		log.Fatalf("plan: %v", err)
	}
	report["plan_rubbers"] = len(plan.Rubbers)
	report["plan_skipped_bye"] = plan.SkippedBye
	report["plan_warnings"] = plan.Warnings
	report["team_config_after"] = plan.Config
	rubbersOut := make([]map[string]any, 0, len(plan.Rubbers))
	for _, r := range plan.Rubbers {
		rubbersOut = append(rubbersOut, map[string]any{
			"position": r.Position,
			"kind":     r.Kind,
			"label":    r.Label,
			"match_id": r.MatchID,
			"home":     []string{r.HomePlayerID, r.HomePartnerID},
			"away":     []string{r.AwayPlayerID, r.AwayPartnerID},
		})
	}
	report["rubbers"] = rubbersOut

	home, away, err := resolveTeams(active, *homeTeamID, *awayTeamID)
	if err != nil {
		report["team_resolve_error"] = err.Error()
		printJSON(report)
		os.Exit(2)
	}
	report["home_team"] = map[string]any{"id": uuidString(home.ID), "name": home.Name}
	report["away_team"] = map[string]any{"id": uuidString(away.ID), "name": away.Name}

	if !*apply {
		report["result"] = "dry_run_ok"
		printJSON(report)
		return
	}

	if tour.Type != sqlc.TournamentTypeTeams {
		report["result"] = "refused_not_team_tournament"
		report["hint"] = "сначала смените type турнира на teams в админке/SQL"
		printJSON(report)
		os.Exit(2)
	}

	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		log.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)
	q := store.Queries.WithTx(tx)

	rawCfg, err := json.Marshal(plan.Config)
	if err != nil {
		log.Fatalf("marshal config: %v", err)
	}
	if _, err := q.UpdateTournamentTeamConfig(ctx, sqlc.UpdateTournamentTeamConfigParams{
		ID:         tour.ID,
		TeamConfig: rawCfg,
	}); err != nil {
		log.Fatalf("update config: %v", err)
	}

	var tie sqlc.TeamTie
	if len(ties) == 0 {
		tie, err = q.CreateTeamTie(ctx, sqlc.CreateTeamTieParams{
			ClubID:       tour.ClubID,
			TournamentID: tour.ID,
			BracketKey:   "T-MIGRATE-1",
			Stage:        "main",
			RoundIndex:   0,
			Position:     0,
			RoundLabel:   "Встреча",
			HomeTeamID:   home.ID,
			AwayTeamID:   away.ID,
		})
		if err != nil {
			log.Fatalf("create tie: %v", err)
		}
	} else if len(ties) == 1 {
		tie = ties[0]
		if !tie.HomeTeamID.Valid || !tie.AwayTeamID.Valid {
			if err := q.SetTeamTieHomeTeam(ctx, sqlc.SetTeamTieHomeTeamParams{ID: tie.ID, HomeTeamID: home.ID}); err != nil {
				log.Fatalf("set home: %v", err)
			}
			if err := q.SetTeamTieAwayTeam(ctx, sqlc.SetTeamTieAwayTeamParams{ID: tie.ID, AwayTeamID: away.ID}); err != nil {
				log.Fatalf("set away: %v", err)
			}
			tie, err = q.GetTeamTieByID(ctx, tie.ID)
			if err != nil {
				log.Fatalf("reload tie: %v", err)
			}
		}
	} else {
		report["result"] = "refused_multiple_ties"
		report["hint"] = "укажите вручную какую встречу наполнять; сейчас несколько team_ties"
		printJSON(report)
		os.Exit(2)
	}

	existingRubbers, err := q.ListTeamRubbersByTie(ctx, tie.ID)
	if err != nil {
		log.Fatalf("list rubbers: %v", err)
	}
	nextPos := len(existingRubbers) + 1
	for _, row := range existingRubbers {
		if int(row.Position) >= nextPos {
			nextPos = int(row.Position) + 1
		}
	}

	created := 0
	for i, rubber := range plan.Rubbers {
		pos := nextPos + i
		matchID, err := uuidx.Parse(rubber.MatchID)
		if err != nil {
			log.Fatalf("match id: %v", err)
		}
		// Relabel match as team rubber; keep scores/status/players.
		_, err = tx.Exec(ctx, `
			UPDATE matches
			SET stage = 'team',
			    bracket_key = $2,
			    position = $3,
			    round_label = $4,
			    updated_at = now()
			WHERE id = $1
		`, matchID, "team:"+tie.BracketKey+":r"+fmt.Sprintf("%d", pos), pos-1, "Встреча · "+rubber.Label)
		if err != nil {
			log.Fatalf("update match: %v", err)
		}
		createdRubber, err := q.CreateTeamRubber(ctx, sqlc.CreateTeamRubberParams{
			ClubID:    tour.ClubID,
			TeamTieID: tie.ID,
			Position:  int32(pos),
			Kind:      rubber.Kind,
			MatchID:   matchID,
		})
		if err != nil {
			log.Fatalf("create rubber: %v", err)
		}
		homePlayer := parseOptionalUUID(rubber.HomePlayerID)
		homePartner := parseOptionalUUID(rubber.HomePartnerID)
		awayPlayer := parseOptionalUUID(rubber.AwayPlayerID)
		awayPartner := parseOptionalUUID(rubber.AwayPartnerID)
		if err := q.UpdateTeamRubberHomePlayers(ctx, sqlc.UpdateTeamRubberHomePlayersParams{
			ID:            createdRubber.ID,
			HomePlayerID:  homePlayer,
			HomePartnerID: homePartner,
		}); err != nil {
			log.Fatalf("home players: %v", err)
		}
		if err := q.UpdateTeamRubberAwayPlayers(ctx, sqlc.UpdateTeamRubberAwayPlayersParams{
			ID:            createdRubber.ID,
			AwayPlayerID:  awayPlayer,
			AwayPartnerID: awayPartner,
		}); err != nil {
			log.Fatalf("away players: %v", err)
		}
		created++
	}

	if err := tx.Commit(ctx); err != nil {
		log.Fatalf("commit: %v", err)
	}
	report["result"] = "applied"
	report["rubbers_created"] = created
	report["tie_id"] = uuidString(tie.ID)
	printJSON(report)
}

func resolveTeams(active []sqlc.Team, homeID, awayID string) (sqlc.Team, sqlc.Team, error) {
	if homeID != "" && awayID != "" {
		var home, away sqlc.Team
		var okHome, okAway bool
		for _, t := range active {
			if uuidString(t.ID) == homeID {
				home, okHome = t, true
			}
			if uuidString(t.ID) == awayID {
				away, okAway = t, true
			}
		}
		if !okHome || !okAway {
			return sqlc.Team{}, sqlc.Team{}, fmt.Errorf("не найдены команды home/away среди active")
		}
		return home, away, nil
	}
	if len(active) != 2 {
		return sqlc.Team{}, sqlc.Team{}, fmt.Errorf("нужны ровно 2 active команды или флаги -home/-away (сейчас %d)", len(active))
	}
	return active[0], active[1], nil
}

func summarizeTeams(rows []sqlc.Team) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, t := range rows {
		out = append(out, map[string]any{"id": uuidString(t.ID), "name": t.Name, "status": t.Status})
	}
	return out
}

func parseOptionalUUID(raw string) pgtype.UUID {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pgtype.UUID{}
	}
	id, err := uuidx.Parse(raw)
	if err != nil {
		return pgtype.UUID{}
	}
	return id
}

func uuidString(id pgtype.UUID) string {
	return uuidx.String(id)
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
