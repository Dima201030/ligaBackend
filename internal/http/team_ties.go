package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/rating"
	"github.com/Dima201030/ligaBackend/internal/teams"
	"github.com/Dima201030/ligaBackend/internal/uuidx"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type teamBriefJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Seed *int   `json:"seed,omitempty"`
}

type lineupPlayerJSON struct {
	PlayerID  string `json:"playerId"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

type teamRubberJSON struct {
	ID          string             `json:"id"`
	Position    int                `json:"position"`
	Kind        string             `json:"kind"`
	Label       string             `json:"label"`
	MatchID     string             `json:"matchId,omitempty"`
	Home        []lineupPlayerJSON `json:"home"`
	Away        []lineupPlayerJSON `json:"away"`
	Status      string             `json:"status,omitempty"`
	WinnerSide  *int               `json:"winnerSide,omitempty"`
	ScoreText   *string            `json:"scoreText,omitempty"`
	ScoreSets   json.RawMessage    `json:"scoreSets,omitempty"`
	ScheduledAt *string            `json:"scheduledAt,omitempty"`
	Court       *string            `json:"court,omitempty"`
}

type teamTieJSON struct {
	ID                  string           `json:"id"`
	BracketKey          string           `json:"bracketKey"`
	Stage               string           `json:"stage"`
	RoundIndex          int              `json:"roundIndex"`
	RoundLabel          string           `json:"roundLabel"`
	Position            int              `json:"position"`
	HomeTeam            *teamBriefJSON   `json:"homeTeam,omitempty"`
	AwayTeam            *teamBriefJSON   `json:"awayTeam,omitempty"`
	Status              string           `json:"status"`
	ScheduledAt         *string          `json:"scheduledAt,omitempty"`
	Court               *string          `json:"court,omitempty"`
	HomePoints          int              `json:"homePoints"`
	AwayPoints          int              `json:"awayPoints"`
	WinnerTeamID        string           `json:"winnerTeamId,omitempty"`
	Version             int              `json:"version"`
	HomeLineupPublished bool             `json:"homeLineupPublished"`
	AwayLineupPublished bool             `json:"awayLineupPublished"`
	Rubbers             []teamRubberJSON `json:"rubbers"`
	LineupHidden        bool             `json:"lineupHidden,omitempty"`
}

type teamTiesJSON struct {
	Format string        `json:"format"`
	Ties   []teamTieJSON `json:"ties"`
}

type generateTeamTiesRequest struct {
	ThirdPlace bool `json:"third_place"`
}

type teamTieLineupRequest struct {
	TeamID  string `json:"teamId"`
	Rubbers []struct {
		Position  int    `json:"position"`
		PlayerID  string `json:"playerId"`
		PartnerID string `json:"partnerId"`
	} `json:"rubbers"`
}

type teamTiePublishRequest struct {
	TeamID string `json:"teamId"`
}

type teamTieScheduleRequest struct {
	ScheduledAt *string `json:"scheduled_at"`
	Court       *string `json:"court"`
	Version     int     `json:"version"`
}

type teamTiePairingRubber struct {
	Position      int    `json:"position"`
	HomePlayerID  string `json:"homePlayerId"`
	HomePartnerID string `json:"homePartnerId"`
	AwayPlayerID  string `json:"awayPlayerId"`
	AwayPartnerID string `json:"awayPartnerId"`
}

type teamTiePairingsRequest struct {
	Rubbers []teamTiePairingRubber `json:"rubbers"`
	Publish bool                   `json:"publish"`
}

type createTeamTieRequest struct {
	HomeTeamID string `json:"homeTeamId"`
	AwayTeamID string `json:"awayTeamId"`
	RoundLabel string `json:"roundLabel"`
	Stage      string `json:"stage"`
}

type addTeamTieRubberRequest struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

func (s *Server) handleListOrganizerTeamTies(w http.ResponseWriter, r *http.Request) {
	tour, err := s.loadOrganizerTeamTournament(r)
	if err != nil {
		writeTeamTournamentError(w, err)
		return
	}
	out, err := s.buildTeamTies(r.Context(), tour, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречи")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGenerateTeamTies(w http.ResponseWriter, r *http.Request) {
	tour, err := s.loadOrganizerTeamTournament(r)
	if err != nil {
		writeTeamTournamentError(w, err)
		return
	}
	var req generateTeamTiesRequest
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
			return
		}
	}
	cfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		writeError(w, http.StatusConflict, "config_invalid", err.Error())
		return
	}
	existing, err := s.store.Queries.CountTeamTiesByTournament(r.Context(), sqlc.CountTeamTiesByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить сетку")
		return
	}
	if existing > 0 {
		writeError(w, http.StatusConflict, "ties_exist", "Сетка уже создана — сначала сбросьте её")
		return
	}
	rows, err := s.store.Queries.ListTeamsByTournament(r.Context(), sqlc.ListTeamsByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить команды")
		return
	}
	entries := make([]teams.Entry, 0, len(rows))
	for _, row := range rows {
		if row.Status != "active" {
			continue
		}
		var seed *int
		if row.Seed.Valid {
			v := int(row.Seed.Int32)
			seed = &v
		}
		entries = append(entries, teams.Entry{TeamID: uuidString(row.ID), Name: row.Name, Seed: seed})
	}
	if len(entries) < 2 {
		writeError(w, http.StatusBadRequest, "validation", "Для сетки нужно минимум две команды")
		return
	}
	if len(entries) > 32 {
		writeError(w, http.StatusBadRequest, "validation", "В командном турнире — не больше 32 команд")
		return
	}
	members, err := s.store.Queries.ListTeamMembersByTournament(r.Context(), sqlc.ListTeamMembersByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить составы")
		return
	}
	// Each team is checked independently against the shared floor. Opposing
	// teams may differ in headcount (e.g. 3 and 5) as long as every active
	// team meets MinRoster(); equal sizes are not required.
	perTeam := map[string]int{}
	for _, m := range members {
		perTeam[uuidString(m.TeamID)]++
	}
	for _, e := range entries {
		if perTeam[e.TeamID] < cfg.MinRoster() {
			writeError(w, http.StatusConflict, "roster_short", "В команде «"+e.Name+"» меньше игроков, чем требует регламент")
			return
		}
	}

	var plan []teams.Tie
	switch tour.Format {
	case sqlc.TournamentFormatOlympic:
		plan = teams.GenerateOlympic(entries, req.ThirdPlace)
	case sqlc.TournamentFormatRoundRobin:
		plan = teams.GenerateRoundRobin(entries)
	default:
		writeError(w, http.StatusBadRequest, "format_unsupported", "Для командных турниров доступны олимпийская и круговая системы")
		return
	}
	if len(plan) == 0 {
		writeError(w, http.StatusBadRequest, "validation", "Не удалось построить сетку")
		return
	}

	tx, err := s.store.Pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать сетку")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.store.Queries.WithTx(tx)

	if err := q.DeleteTeamRubberMatches(r.Context(), tour.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось очистить мини-матчи")
		return
	}
	if err := q.DeleteTeamTiesByTournament(r.Context(), sqlc.DeleteTeamTiesByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось очистить сетку")
		return
	}

	keyToID := map[string]pgtype.UUID{}
	for _, t := range plan {
		home := teamUUID(t.Home)
		away := teamUUID(t.Away)
		tie, err := q.CreateTeamTie(r.Context(), sqlc.CreateTeamTieParams{
			ClubID:       tour.ClubID,
			TournamentID: tour.ID,
			BracketKey:   t.BracketKey,
			Stage:        t.Stage,
			RoundIndex:   int32(t.RoundIndex),
			Position:     int32(t.Position),
			RoundLabel:   t.RoundLabel,
			HomeTeamID:   home,
			AwayTeamID:   away,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать встречу")
			return
		}
		keyToID[t.BracketKey] = tie.ID

		for i, rubber := range cfg.Rubbers {
			match, err := q.CreateMatch(r.Context(), sqlc.CreateMatchParams{
				TournamentID:  tour.ID,
				BracketKey:    "team:" + t.BracketKey + ":r" + strconv.Itoa(i+1),
				Stage:         "team",
				RoundIndex:    int32(t.RoundIndex),
				Position:      int32(i),
				RoundLabel:    t.RoundLabel + " · " + cfg.RubberLabel(i),
				Status:        sqlc.MatchStatusScheduled,
				WinnerSide:    pgtype.Int2{},
				IsBye:         false,
				NextSlot:      pgtype.Int2{},
				LoserNextSlot: pgtype.Int2{},
			})
			if err != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать мини-матч")
				return
			}
			for side := int16(1); side <= 2; side++ {
				label := "TBD"
				if side == 1 && t.Home != nil {
					label = t.Home.Name
				}
				if side == 2 && t.Away != nil {
					label = t.Away.Name
				}
				if _, err := q.CreateMatchSide(r.Context(), sqlc.CreateMatchSideParams{
					MatchID: match.ID,
					Side:    side,
					Label:   pgtype.Text{String: label, Valid: true},
				}); err != nil {
					writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать сторону мини-матча")
					return
				}
			}
			if _, err := q.CreateTeamRubber(r.Context(), sqlc.CreateTeamRubberParams{
				ClubID:    tour.ClubID,
				TeamTieID: tie.ID,
				Position:  int32(i + 1),
				Kind:      rubber.Kind,
				MatchID:   match.ID,
			}); err != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать мини-матч")
				return
			}
		}
	}
	for _, t := range plan {
		if t.NextKey != "" {
			if err := q.LinkTeamTieNext(r.Context(), sqlc.LinkTeamTieNextParams{
				TournamentID: tour.ID,
				BracketKey:   t.NextKey,
				NextSlot:     pgtype.Int2{Int16: int16(t.NextSlot), Valid: true},
				BracketKey_2: t.BracketKey,
			}); err != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось связать встречи")
				return
			}
		}
		if t.LoserNextKey != "" {
			if err := q.LinkTeamTieLoserNext(r.Context(), sqlc.LinkTeamTieLoserNextParams{
				TournamentID:  tour.ID,
				BracketKey:    t.LoserNextKey,
				LoserNextSlot: pgtype.Int2{Int16: int16(t.LoserNextSlot), Valid: true},
				BracketKey_2:  t.BracketKey,
			}); err != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось связать встречи")
				return
			}
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить сетку")
		return
	}
	out, err := s.buildTeamTies(r.Context(), tour, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречи")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleResetTeamTies(w http.ResponseWriter, r *http.Request) {
	tour, err := s.loadOrganizerTeamTournament(r)
	if err != nil {
		writeTeamTournamentError(w, err)
		return
	}
	tx, err := s.store.Pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сбросить сетку")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.store.Queries.WithTx(tx)
	if err := q.DeleteTeamRubberMatches(r.Context(), tour.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось удалить мини-матчи")
		return
	}
	if err := q.DeleteTeamTiesByTournament(r.Context(), sqlc.DeleteTeamTiesByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сбросить сетку")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сбросить сетку")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetOrganizerTeamTie(w http.ResponseWriter, r *http.Request) {
	tie, tour, err := s.loadTeamTieForOrganizer(r)
	if err != nil {
		writeTeamTieError(w, err)
		return
	}
	out, err := s.buildTeamTie(r.Context(), tour, tie, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateTeamTie(w http.ResponseWriter, r *http.Request) {
	tour, err := s.loadOrganizerTeamTournament(r)
	if err != nil {
		writeTeamTournamentError(w, err)
		return
	}
	cfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		writeError(w, http.StatusConflict, "config_invalid", err.Error())
		return
	}
	var req createTeamTieRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	homeID, err := parseUUID(strings.TrimSpace(req.HomeTeamID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Укажите команду хозяев")
		return
	}
	awayID, err := parseUUID(strings.TrimSpace(req.AwayTeamID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Укажите команду гостей")
		return
	}
	if uuidString(homeID) == uuidString(awayID) {
		writeError(w, http.StatusBadRequest, "validation", "Во встрече должны играть две разные команды")
		return
	}
	homeTeam, err := s.store.Queries.GetTeamByID(r.Context(), homeID)
	if err != nil || uuidString(homeTeam.TournamentID) != uuidString(tour.ID) {
		writeError(w, http.StatusBadRequest, "validation", "Команда хозяев не найдена в турнире")
		return
	}
	awayTeam, err := s.store.Queries.GetTeamByID(r.Context(), awayID)
	if err != nil || uuidString(awayTeam.TournamentID) != uuidString(tour.ID) {
		writeError(w, http.StatusBadRequest, "validation", "Команда гостей не найдена в турнире")
		return
	}
	if homeTeam.Status != "active" || awayTeam.Status != "active" {
		writeError(w, http.StatusConflict, "team_inactive", "Обе команды должны быть активны")
		return
	}
	existing, err := s.store.Queries.CountTeamTiesByTournament(r.Context(), sqlc.CountTeamTiesByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить сетку")
		return
	}
	stage := strings.TrimSpace(req.Stage)
	if stage == "" {
		stage = "main"
	}
	label := strings.TrimSpace(req.RoundLabel)
	if label == "" {
		label = "Встреча"
	}
	key := "T-C" + strconv.Itoa(int(existing)+1)

	tx, err := s.store.Pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать встречу")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.store.Queries.WithTx(tx)
	tie, err := q.CreateTeamTie(r.Context(), sqlc.CreateTeamTieParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
		BracketKey:   key,
		Stage:        stage,
		RoundIndex:   0,
		Position:     int32(existing),
		RoundLabel:   label,
		HomeTeamID:   homeID,
		AwayTeamID:   awayID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать встречу")
		return
	}
	if err := createRubbersForTie(r.Context(), q, tour, tie, cfg, label, 0); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить встречу")
		return
	}
	out, err := s.buildTeamTie(r.Context(), tour, tie, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func createRubbersForTie(
	ctx context.Context,
	q *sqlc.Queries,
	tour sqlc.Tournament,
	tie sqlc.TeamTie,
	cfg teams.Config,
	roundLabel string,
	roundIndex int,
) error {
	homeName := "TBD"
	awayName := "TBD"
	teamsRows, err := q.ListTeamsByTournament(ctx, sqlc.ListTeamsByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		return errors.New("Не удалось загрузить команды")
	}
	for _, row := range teamsRows {
		if tie.HomeTeamID.Valid && uuidString(row.ID) == uuidString(tie.HomeTeamID) {
			homeName = row.Name
		}
		if tie.AwayTeamID.Valid && uuidString(row.ID) == uuidString(tie.AwayTeamID) {
			awayName = row.Name
		}
	}
	for i, rubber := range cfg.Rubbers {
		match, err := q.CreateMatch(ctx, sqlc.CreateMatchParams{
			TournamentID:  tour.ID,
			BracketKey:    "team:" + tie.BracketKey + ":r" + strconv.Itoa(i+1),
			Stage:         "team",
			RoundIndex:    int32(roundIndex),
			Position:      int32(i),
			RoundLabel:    roundLabel + " · " + cfg.RubberLabel(i),
			Status:        sqlc.MatchStatusScheduled,
			WinnerSide:    pgtype.Int2{},
			IsBye:         false,
			NextSlot:      pgtype.Int2{},
			LoserNextSlot: pgtype.Int2{},
		})
		if err != nil {
			return errors.New("Не удалось создать мини-матч")
		}
		sides := []struct {
			side  int16
			label string
		}{
			{1, homeName},
			{2, awayName},
		}
		for _, side := range sides {
			if _, err := q.CreateMatchSide(ctx, sqlc.CreateMatchSideParams{
				MatchID: match.ID,
				Side:    side.side,
				Label:   pgtype.Text{String: side.label, Valid: true},
			}); err != nil {
				return errors.New("Не удалось создать сторону мини-матча")
			}
		}
		if _, err := q.CreateTeamRubber(ctx, sqlc.CreateTeamRubberParams{
			ClubID:    tour.ClubID,
			TeamTieID: tie.ID,
			Position:  int32(i + 1),
			Kind:      rubber.Kind,
			MatchID:   match.ID,
		}); err != nil {
			return errors.New("Не удалось создать мини-матч")
		}
	}
	return nil
}

func (s *Server) handleSaveTeamTieLineup(w http.ResponseWriter, r *http.Request) {
	tie, tour, err := s.loadTeamTieForOrganizer(r)
	if err != nil {
		writeTeamTieError(w, err)
		return
	}
	cfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		writeError(w, http.StatusConflict, "config_invalid", err.Error())
		return
	}
	var req teamTieLineupRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	teamID, err := parseUUID(strings.TrimSpace(req.TeamID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Укажите команду")
		return
	}
	home := tie.HomeTeamID.Valid && uuidString(tie.HomeTeamID) == uuidString(teamID)
	away := tie.AwayTeamID.Valid && uuidString(tie.AwayTeamID) == uuidString(teamID)
	if !home && !away {
		writeError(w, http.StatusBadRequest, "validation", "Команда не играет в этой встрече")
		return
	}
	if home && tie.HomeLineupAt.Valid {
		writeError(w, http.StatusConflict, "lineup_published", "Расстановка уже опубликована")
		return
	}
	if away && tie.AwayLineupAt.Valid {
		writeError(w, http.StatusConflict, "lineup_published", "Расстановка уже опубликована")
		return
	}
	members, err := s.store.Queries.ListTeamMembersByTournament(r.Context(), sqlc.ListTeamMembersByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить состав")
		return
	}
	roster := map[string]bool{}
	for _, m := range members {
		if uuidString(m.TeamID) == uuidString(teamID) {
			roster[uuidString(m.PlayerID)] = true
		}
	}
	rubbers, err := s.store.Queries.ListTeamRubbersByTie(r.Context(), tie.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить мини-матчи")
		return
	}
	byPosition := map[int]sqlc.ListTeamRubbersByTieRow{}
	used := map[string]int{}
	openPositions := map[int]bool{}
	for _, row := range rubbers {
		byPosition[int(row.Position)] = row
		status := ""
		if row.MatchStatus.Valid {
			status = string(row.MatchStatus.MatchStatus)
		}
		if rubberFinished(status) {
			if home {
				countRubberPlayers(used, row.HomePlayerID, row.HomePartnerID)
			} else {
				countRubberPlayers(used, row.AwayPlayerID, row.AwayPartnerID)
			}
			continue
		}
		openPositions[int(row.Position)] = true
	}
	if len(openPositions) == 0 {
		writeError(w, http.StatusConflict, "all_finished", "Все мини-матчи уже сыграны")
		return
	}
	type assignment struct {
		rubberID pgtype.UUID
		player   pgtype.UUID
		partner  pgtype.UUID
	}
	list := make([]assignment, 0, len(openPositions))
	seen := map[int]bool{}
	for _, item := range req.Rubbers {
		row, ok := byPosition[item.Position]
		if !ok || seen[item.Position] {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный номер мини-матча")
			return
		}
		seen[item.Position] = true
		if !openPositions[item.Position] {
			continue
		}
		playerID := strings.TrimSpace(item.PlayerID)
		if playerID == "" {
			writeError(w, http.StatusBadRequest, "validation", "Укажите игрока во всех открытых мини-матчах")
			return
		}
		if !roster[playerID] {
			writeError(w, http.StatusBadRequest, "validation", "Игрок не входит в состав команды")
			return
		}
		parsedPlayer, err := parseUUID(playerID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный игрок")
			return
		}
		used[playerID]++
		var partner pgtype.UUID
		if row.Kind == "doubles" {
			partnerID := strings.TrimSpace(item.PartnerID)
			if partnerID == "" {
				writeError(w, http.StatusBadRequest, "validation", "В паре нужны два игрока")
				return
			}
			if partnerID == playerID || !roster[partnerID] {
				writeError(w, http.StatusBadRequest, "validation", "Партнёр должен быть другим игроком команды")
				return
			}
			parsedPartner, err := parseUUID(partnerID)
			if err != nil {
				writeError(w, http.StatusBadRequest, "validation", "Некорректный партнёр")
				return
			}
			partner = parsedPartner
			used[partnerID]++
		} else if strings.TrimSpace(item.PartnerID) != "" {
			writeError(w, http.StatusBadRequest, "validation", "В одиночке не может быть партнёра")
			return
		}
		list = append(list, assignment{rubberID: row.ID, player: parsedPlayer, partner: partner})
		delete(openPositions, item.Position)
	}
	if len(openPositions) > 0 {
		writeError(w, http.StatusBadRequest, "validation", "Заполните все открытые мини-матчи")
		return
	}
	limit := cfg.MaxRubbersPerPlayer
	if limit < 1 {
		limit = 1
	}
	for playerID, n := range used {
		if n > limit {
			writeError(w, http.StatusBadRequest, "validation", "Игрок "+playerID+" заявлен в слишком многих мини-матчах")
			return
		}
	}

	tx, err := s.store.Pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить расстановку")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.store.Queries.WithTx(tx)
	for _, a := range list {
		if home {
			if err := q.UpdateTeamRubberHomePlayers(r.Context(), sqlc.UpdateTeamRubberHomePlayersParams{
				ID:            a.rubberID,
				HomePlayerID:  a.player,
				HomePartnerID: a.partner,
			}); err != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить расстановку")
				return
			}
			continue
		}
		if err := q.UpdateTeamRubberAwayPlayers(r.Context(), sqlc.UpdateTeamRubberAwayPlayersParams{
			ID:            a.rubberID,
			AwayPlayerID:  a.player,
			AwayPartnerID: a.partner,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить расстановку")
			return
		}
	}
	if err := s.syncTeamTieMatchSides(r.Context(), q, tie.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось перенести расстановку в матчи")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить расстановку")
		return
	}
	updated, err := s.store.Queries.GetTeamTieByID(r.Context(), tie.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	out, err := s.buildTeamTie(r.Context(), tour, updated, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSaveTeamTiePairings(w http.ResponseWriter, r *http.Request) {
	tie, tour, err := s.loadTeamTieForOrganizer(r)
	if err != nil {
		writeTeamTieError(w, err)
		return
	}
	if !tie.HomeTeamID.Valid || !tie.AwayTeamID.Valid {
		writeError(w, http.StatusConflict, "teams_pending", "Обе команды встречи ещё не определены")
		return
	}
	cfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		writeError(w, http.StatusConflict, "config_invalid", err.Error())
		return
	}
	var req teamTiePairingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	members, err := s.store.Queries.ListTeamMembersByTournament(r.Context(), sqlc.ListTeamMembersByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить составы")
		return
	}
	homeRoster := map[string]bool{}
	awayRoster := map[string]bool{}
	homeTeam := uuidString(tie.HomeTeamID)
	awayTeam := uuidString(tie.AwayTeamID)
	for _, m := range members {
		id := uuidString(m.PlayerID)
		switch uuidString(m.TeamID) {
		case homeTeam:
			homeRoster[id] = true
		case awayTeam:
			awayRoster[id] = true
		}
	}
	rubbers, err := s.store.Queries.ListTeamRubbersByTie(r.Context(), tie.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить мини-матчи")
		return
	}
	byPosition := map[int]sqlc.ListTeamRubbersByTieRow{}
	homeUsed := map[string]int{}
	awayUsed := map[string]int{}
	openPositions := map[int]bool{}
	for _, row := range rubbers {
		byPosition[int(row.Position)] = row
		status := ""
		if row.MatchStatus.Valid {
			status = string(row.MatchStatus.MatchStatus)
		}
		if rubberFinished(status) {
			// Keep recorded results fixed; still count toward rotation limit.
			countRubberPlayers(homeUsed, row.HomePlayerID, row.HomePartnerID)
			countRubberPlayers(awayUsed, row.AwayPlayerID, row.AwayPartnerID)
			continue
		}
		openPositions[int(row.Position)] = true
	}
	if len(openPositions) == 0 {
		writeError(w, http.StatusConflict, "all_finished", "Все мини-матчи уже сыграны")
		return
	}
	type assignment struct {
		rubberID    pgtype.UUID
		homePlayer  pgtype.UUID
		homePartner pgtype.UUID
		awayPlayer  pgtype.UUID
		awayPartner pgtype.UUID
	}
	list := make([]assignment, 0, len(openPositions))
	seenPositions := map[int]bool{}
	for _, item := range req.Rubbers {
		row, ok := byPosition[item.Position]
		if !ok || seenPositions[item.Position] {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный номер мини-матча")
			return
		}
		seenPositions[item.Position] = true
		if !openPositions[item.Position] {
			continue
		}
		homePlayer, homePartner, err := parseSidePlayers(item.HomePlayerID, item.HomePartnerID, row.Kind, homeRoster, "хозяев")
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation", err.Error())
			return
		}
		awayPlayer, awayPartner, err := parseSidePlayers(item.AwayPlayerID, item.AwayPartnerID, row.Kind, awayRoster, "гостей")
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation", err.Error())
			return
		}
		// Inter-team only: refuse if any player appears on both sides.
		if homeRoster[uuidString(awayPlayer)] || awayRoster[uuidString(homePlayer)] {
			writeError(w, http.StatusBadRequest, "validation", "В мини-матче могут встретиться только игроки разных команд")
			return
		}
		homeUsed[uuidString(homePlayer)]++
		awayUsed[uuidString(awayPlayer)]++
		if homePartner.Valid {
			homeUsed[uuidString(homePartner)]++
		}
		if awayPartner.Valid {
			awayUsed[uuidString(awayPartner)]++
		}
		list = append(list, assignment{
			rubberID:    row.ID,
			homePlayer:  homePlayer,
			homePartner: homePartner,
			awayPlayer:  awayPlayer,
			awayPartner: awayPartner,
		})
		delete(openPositions, item.Position)
	}
	if len(openPositions) > 0 {
		writeError(w, http.StatusBadRequest, "validation", "Заполните все открытые мини-матчи")
		return
	}
	limit := cfg.MaxRubbersPerPlayer
	if limit < 1 {
		limit = 1
	}
	for playerID, n := range homeUsed {
		if n > limit {
			writeError(w, http.StatusBadRequest, "validation", "Игрок хозяев заявлен в слишком многих мини-матчах: "+playerID)
			return
		}
	}
	for playerID, n := range awayUsed {
		if n > limit {
			writeError(w, http.StatusBadRequest, "validation", "Игрок гостей заявлен в слишком многих мини-матчах: "+playerID)
			return
		}
	}

	tx, err := s.store.Pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить пары")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.store.Queries.WithTx(tx)
	for _, a := range list {
		if err := q.UpdateTeamRubberHomePlayers(r.Context(), sqlc.UpdateTeamRubberHomePlayersParams{
			ID:            a.rubberID,
			HomePlayerID:  a.homePlayer,
			HomePartnerID: a.homePartner,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить пары")
			return
		}
		if err := q.UpdateTeamRubberAwayPlayers(r.Context(), sqlc.UpdateTeamRubberAwayPlayersParams{
			ID:            a.rubberID,
			AwayPlayerID:  a.awayPlayer,
			AwayPartnerID: a.awayPartner,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить пары")
			return
		}
	}
	if err := s.syncTeamTieMatchSides(r.Context(), q, tie.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось перенести пары в матчи")
		return
	}
	updated := tie
	if req.Publish {
		updated, err = q.PublishTeamTieHomeLineup(r.Context(), sqlc.PublishTeamTieHomeLineupParams{ClubID: tour.ClubID, ID: tie.ID})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось опубликовать расстановку")
			return
		}
		updated, err = q.PublishTeamTieAwayLineup(r.Context(), sqlc.PublishTeamTieAwayLineupParams{ClubID: tour.ClubID, ID: tie.ID})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось опубликовать расстановку")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить пары")
		return
	}
	if !req.Publish {
		fresh, err := s.store.Queries.GetTeamTieByID(r.Context(), tie.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
			return
		}
		updated = fresh
	}
	out, err := s.buildTeamTie(r.Context(), tour, updated, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSuggestTeamTiePairings(w http.ResponseWriter, r *http.Request) {
	tie, tour, err := s.loadTeamTieForOrganizer(r)
	if err != nil {
		writeTeamTieError(w, err)
		return
	}
	if !tie.HomeTeamID.Valid || !tie.AwayTeamID.Valid {
		writeError(w, http.StatusConflict, "teams_pending", "Обе команды встречи ещё не определены")
		return
	}
	cfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		writeError(w, http.StatusConflict, "config_invalid", err.Error())
		return
	}
	members, err := s.store.Queries.ListTeamMembersByTournament(r.Context(), sqlc.ListTeamMembersByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить составы")
		return
	}
	homeTeam := uuidString(tie.HomeTeamID)
	awayTeam := uuidString(tie.AwayTeamID)
	var home, away []teams.RatedPlayer
	for _, m := range members {
		p := teams.RatedPlayer{PlayerID: uuidString(m.PlayerID), Rating: m.Rating}
		switch uuidString(m.TeamID) {
		case homeTeam:
			home = append(home, p)
		case awayTeam:
			away = append(away, p)
		}
	}
	rows, err := s.store.Queries.ListTeamRubbersByTie(r.Context(), tie.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить мини-матчи")
		return
	}
	matchIDs := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		if row.MatchID.Valid {
			matchIDs = append(matchIDs, row.MatchID)
		}
	}
	sidesByMatch := map[string]map[int16]sqlc.MatchSide{}
	if len(matchIDs) > 0 {
		sides, err := s.store.Queries.ListMatchSidesByMatchIDs(r.Context(), matchIDs)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить стороны матчей")
			return
		}
		for _, side := range sides {
			mid := uuidString(side.MatchID)
			if sidesByMatch[mid] == nil {
				sidesByMatch[mid] = map[int16]sqlc.MatchSide{}
			}
			sidesByMatch[mid][side.Side] = side
		}
	}
	templates := make([]teams.Rubber, 0, len(rows))
	for _, row := range rows {
		label := cfg.RubberLabel(int(row.Position) - 1)
		if label == "" {
			if row.Kind == "doubles" {
				label = fmt.Sprintf("Пара %d", row.Position)
			} else {
				label = fmt.Sprintf("Одиночка %d", row.Position)
			}
		}
		templates = append(templates, teams.Rubber{Kind: row.Kind, Label: label})
	}
	suggested, err := teams.SuggestPairingsForRubbers(cfg, templates, home, away)
	if err != nil {
		writeError(w, http.StatusConflict, "suggest_failed", err.Error())
		return
	}
	// Preserve recorded results: only return suggestions for open rubbers,
	// and keep finished slots as currently assigned (rubber cols or match_sides).
	out := make([]teams.SuggestedRubber, 0, len(rows))
	byPos := map[int]teams.SuggestedRubber{}
	for _, item := range suggested {
		byPos[item.Position] = item
	}
	for _, row := range rows {
		pos := int(row.Position)
		status := ""
		if row.MatchStatus.Valid {
			status = string(row.MatchStatus.MatchStatus)
		}
		if rubberFinished(status) {
			matchID := ""
			if row.MatchID.Valid {
				matchID = uuidString(row.MatchID)
			}
			homeSide := sidesByMatch[matchID][1]
			awaySide := sidesByMatch[matchID][2]
			home := teams.CoalesceSidePlayers(
				teams.SidePlayers{PlayerID: optionalUUIDString(row.HomePlayerID), PartnerID: optionalUUIDString(row.HomePartnerID)},
				teams.SidePlayers{PlayerID: optionalUUIDString(homeSide.PlayerID), PartnerID: optionalUUIDString(homeSide.PartnerID)},
			)
			away := teams.CoalesceSidePlayers(
				teams.SidePlayers{PlayerID: optionalUUIDString(row.AwayPlayerID), PartnerID: optionalUUIDString(row.AwayPartnerID)},
				teams.SidePlayers{PlayerID: optionalUUIDString(awaySide.PlayerID), PartnerID: optionalUUIDString(awaySide.PartnerID)},
			)
			out = append(out, teams.SuggestedRubber{
				Position:      pos,
				Kind:          row.Kind,
				HomePlayerID:  home.PlayerID,
				HomePartnerID: home.PartnerID,
				AwayPlayerID:  away.PlayerID,
				AwayPartnerID: away.PartnerID,
			})
			continue
		}
		if item, ok := byPos[pos]; ok {
			out = append(out, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rubbers": out})
}

func (s *Server) handleAddTeamTieRubber(w http.ResponseWriter, r *http.Request) {
	tie, tour, err := s.loadTeamTieForOrganizer(r)
	if err != nil {
		writeTeamTieError(w, err)
		return
	}
	if tie.Status == sqlc.MatchStatusCancelled {
		writeError(w, http.StatusConflict, "tie_cancelled", "Встреча отменена")
		return
	}
	cfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		writeError(w, http.StatusConflict, "config_invalid", err.Error())
		return
	}
	var req addTeamTieRubberRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	existing, err := s.store.Queries.ListTeamRubbersByTie(r.Context(), tie.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить мини-матчи")
		return
	}
	if len(existing) >= teams.MaxRubbersPerTie {
		writeError(w, http.StatusConflict, "rubber_limit", fmt.Sprintf("В одной встрече может быть не больше %d мини-матчей", teams.MaxRubbersPerTie))
		return
	}
	// Prefer the living tie's rubber list when this meeting already grew.
	baseCfg := cfg
	if len(existing) > 0 {
		baseCfg.Rubbers = make([]teams.Rubber, 0, len(existing))
		for _, row := range existing {
			label := cfg.RubberLabel(int(row.Position) - 1)
			if label == "" {
				if row.Kind == "doubles" {
					label = fmt.Sprintf("Пара %d", row.Position)
				} else {
					label = fmt.Sprintf("Одиночка %d", row.Position)
				}
			}
			baseCfg.Rubbers = append(baseCfg.Rubbers, teams.Rubber{Kind: row.Kind, Label: label})
		}
	}
	nextCfg, err := teams.AppendRubber(baseCfg, req.Kind, req.Label)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", err.Error())
		return
	}
	newRubber := nextCfg.Rubbers[len(nextCfg.Rubbers)-1]
	nextPos := len(existing) + 1
	for _, row := range existing {
		if int(row.Position) >= nextPos {
			nextPos = int(row.Position) + 1
		}
	}

	// Keep tournament regulation at least as long as this meeting.
	tourCfg := nextCfg
	if len(cfg.Rubbers) > len(existing) {
		// Other meetings may still follow a longer template; only append.
		tourCfg, err = teams.AppendRubber(cfg, req.Kind, newRubber.Label)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation", err.Error())
			return
		}
	}
	rawCfg, err := json.Marshal(tourCfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось обновить регламент")
		return
	}

	tx, err := s.store.Pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось добавить мини-матч")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.store.Queries.WithTx(tx)

	homeName, awayName := "TBD", "TBD"
	teamRows, err := q.ListTeamsByTournament(r.Context(), sqlc.ListTeamsByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить команды")
		return
	}
	for _, row := range teamRows {
		if tie.HomeTeamID.Valid && uuidString(row.ID) == uuidString(tie.HomeTeamID) {
			homeName = row.Name
		}
		if tie.AwayTeamID.Valid && uuidString(row.ID) == uuidString(tie.AwayTeamID) {
			awayName = row.Name
		}
	}
	match, err := q.CreateMatch(r.Context(), sqlc.CreateMatchParams{
		TournamentID:  tour.ID,
		BracketKey:    "team:" + tie.BracketKey + ":r" + strconv.Itoa(nextPos),
		Stage:         "team",
		RoundIndex:    tie.RoundIndex,
		Position:      int32(nextPos - 1),
		RoundLabel:    tie.RoundLabel + " · " + newRubber.Label,
		Status:        sqlc.MatchStatusScheduled,
		WinnerSide:    pgtype.Int2{},
		IsBye:         false,
		NextSlot:      pgtype.Int2{},
		LoserNextSlot: pgtype.Int2{},
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать мини-матч")
		return
	}
	for side, label := range map[int16]string{1: homeName, 2: awayName} {
		if _, err := q.CreateMatchSide(r.Context(), sqlc.CreateMatchSideParams{
			MatchID: match.ID,
			Side:    side,
			Label:   pgtype.Text{String: label, Valid: true},
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать сторону мини-матча")
			return
		}
	}
	if _, err := q.CreateTeamRubber(r.Context(), sqlc.CreateTeamRubberParams{
		ClubID:    tour.ClubID,
		TeamTieID: tie.ID,
		Position:  int32(nextPos),
		Kind:      newRubber.Kind,
		MatchID:   match.ID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать мини-матч")
		return
	}
	updatedTour, err := q.UpdateTournamentTeamConfig(r.Context(), sqlc.UpdateTournamentTeamConfigParams{
		ID:         tour.ID,
		TeamConfig: rawCfg,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось обновить регламент")
		return
	}
	// Reopen a completed meeting so the new rubber can still decide the tie.
	if tie.Status == sqlc.MatchStatusCompleted || tie.WinnerTeamID.Valid {
		status := sqlc.MatchStatusScheduled
		for _, row := range existing {
			if row.MatchStatus.Valid && string(row.MatchStatus.MatchStatus) == "live" {
				status = sqlc.MatchStatusLive
				break
			}
			if row.MatchStatus.Valid && rubberFinished(string(row.MatchStatus.MatchStatus)) && status == sqlc.MatchStatusScheduled {
				status = sqlc.MatchStatusLive
			}
		}
		if err := q.UpdateTeamTieProgress(r.Context(), sqlc.UpdateTeamTieProgressParams{
			ID:           tie.ID,
			HomePoints:   tie.HomePoints,
			AwayPoints:   tie.AwayPoints,
			WinnerTeamID: pgtype.UUID{},
			Status:       status,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось возобновить встречу")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить мини-матч")
		return
	}
	fresh, err := s.store.Queries.GetTeamTieByID(r.Context(), tie.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	out, err := s.buildTeamTie(r.Context(), updatedTour, fresh, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func countRubberPlayers(used map[string]int, player, partner pgtype.UUID) {
	if player.Valid {
		used[uuidString(player)]++
	}
	if partner.Valid {
		used[uuidString(partner)]++
	}
}

func parseSidePlayers(playerID, partnerID, kind string, roster map[string]bool, sideLabel string) (pgtype.UUID, pgtype.UUID, error) {
	playerID = strings.TrimSpace(playerID)
	partnerID = strings.TrimSpace(partnerID)
	if playerID == "" {
		return pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("Укажите игрока стороны %s во всех мини-матчах", sideLabel)
	}
	if !roster[playerID] {
		return pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("Игрок стороны %s должен быть из своей команды", sideLabel)
	}
	player, err := parseUUID(playerID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("Некорректный игрок стороны %s", sideLabel)
	}
	var partner pgtype.UUID
	if kind == "doubles" {
		if partnerID == "" {
			return pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("В паре стороны %s нужны два игрока", sideLabel)
		}
		if partnerID == playerID || !roster[partnerID] {
			return pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("Партнёр стороны %s должен быть другим игроком той же команды", sideLabel)
		}
		partner, err = parseUUID(partnerID)
		if err != nil {
			return pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("Некорректный партнёр стороны %s", sideLabel)
		}
	} else if partnerID != "" {
		return pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("В одиночке стороны %s не может быть партнёра", sideLabel)
	}
	return player, partner, nil
}

func rubberFinished(status string) bool {
	switch status {
	case "completed", "walkover", "bye", "cancelled":
		return true
	default:
		return false
	}
}

func (s *Server) handlePublishTeamTieLineup(w http.ResponseWriter, r *http.Request) {
	tie, tour, err := s.loadTeamTieForOrganizer(r)
	if err != nil {
		writeTeamTieError(w, err)
		return
	}
	var req teamTiePublishRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	teamID, err := parseUUID(strings.TrimSpace(req.TeamID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Укажите команду")
		return
	}
	home := tie.HomeTeamID.Valid && uuidString(tie.HomeTeamID) == uuidString(teamID)
	away := tie.AwayTeamID.Valid && uuidString(tie.AwayTeamID) == uuidString(teamID)
	if !home && !away {
		writeError(w, http.StatusBadRequest, "validation", "Команда не играет в этой встрече")
		return
	}
	rubbers, err := s.store.Queries.ListTeamRubbersByTie(r.Context(), tie.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить расстановку")
		return
	}
	for _, row := range rubbers {
		if home && !row.HomePlayerID.Valid {
			writeError(w, http.StatusConflict, "lineup_incomplete", "Расстановка хозяев заполнена не полностью")
			return
		}
		if away && !row.AwayPlayerID.Valid {
			writeError(w, http.StatusConflict, "lineup_incomplete", "Расстановка гостей заполнена не полностью")
			return
		}
	}
	var updated sqlc.TeamTie
	if home {
		updated, err = s.store.Queries.PublishTeamTieHomeLineup(r.Context(), sqlc.PublishTeamTieHomeLineupParams{ClubID: tour.ClubID, ID: tie.ID})
	} else {
		updated, err = s.store.Queries.PublishTeamTieAwayLineup(r.Context(), sqlc.PublishTeamTieAwayLineupParams{ClubID: tour.ClubID, ID: tie.ID})
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось опубликовать расстановку")
		return
	}
	out, err := s.buildTeamTie(r.Context(), tour, updated, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUnpublishTeamTieLineup(w http.ResponseWriter, r *http.Request) {
	tie, _, err := s.loadTeamTieForOrganizer(r)
	if err != nil {
		writeTeamTieError(w, err)
		return
	}
	var req teamTiePublishRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	teamID, err := parseUUID(strings.TrimSpace(req.TeamID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Укажите команду")
		return
	}
	var q string
	var args []any
	switch {
	case tie.HomeTeamID.Valid && uuidString(tie.HomeTeamID) == uuidString(teamID):
		q = `UPDATE team_ties SET home_lineup_at = NULL, updated_at = now() WHERE id = $1`
		args = []any{tie.ID}
	case tie.AwayTeamID.Valid && uuidString(tie.AwayTeamID) == uuidString(teamID):
		q = `UPDATE team_ties SET away_lineup_at = NULL, updated_at = now() WHERE id = $1`
		args = []any{tie.ID}
	default:
		writeError(w, http.StatusBadRequest, "validation", "Команда не играет в этой встрече")
		return
	}
	if _, err := s.store.Pool.Exec(r.Context(), q, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось снять публикацию")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUpdateTeamTieSchedule(w http.ResponseWriter, r *http.Request) {
	tie, tour, err := s.loadTeamTieForOrganizer(r)
	if err != nil {
		writeTeamTieError(w, err)
		return
	}
	var req teamTieScheduleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	if req.Version > 0 && req.Version != int(tie.Version) {
		writeError(w, http.StatusConflict, "version_conflict", "Встреча уже изменилась, обновите страницу")
		return
	}
	var scheduled pgtype.Timestamptz
	if req.ScheduledAt != nil && strings.TrimSpace(*req.ScheduledAt) != "" {
		ts, err := parseRFC3339(*req.ScheduledAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation", "Некорректная дата встречи")
			return
		}
		scheduled = ts
	}
	court := pgtype.Text{}
	if req.Court != nil && strings.TrimSpace(*req.Court) != "" {
		court = pgtype.Text{String: strings.TrimSpace(*req.Court), Valid: true}
	}
	version := tie.Version
	if version == 0 {
		version = 1
	}
	updated, err := s.store.Queries.UpdateTeamTieSchedule(r.Context(), sqlc.UpdateTeamTieScheduleParams{
		ClubID:      tour.ClubID,
		ID:          tie.ID,
		ScheduledAt: scheduled,
		Court:       court,
		Version:     version,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "version_conflict", "Встреча уже изменилась, обновите страницу")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось обновить встречу")
		return
	}
	out, err := s.buildTeamTie(r.Context(), tour, updated, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречу")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Public endpoints.

func (s *Server) handleListPublicTeamTies(w http.ResponseWriter, r *http.Request) {
	tour, err := s.loadPublicTournament(r)
	if err != nil {
		writeTeamTournamentError(w, err)
		return
	}
	if tour.Type != sqlc.TournamentTypeTeams {
		writeError(w, http.StatusNotFound, "not_found", "Турнир не найден")
		return
	}
	out, err := s.buildTeamTies(r.Context(), tour, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить встречи")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// loadPublicTournament resolves a tournament by slug for the current club.
func (s *Server) loadPublicTournament(r *http.Request) (sqlc.Tournament, error) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	tour, err := s.store.Queries.GetTournamentBySlug(r.Context(), sqlc.GetTournamentBySlugParams{
		ClubID: s.currentClubID(r),
		Slug:   slug,
	})
	if err != nil {
		return sqlc.Tournament{}, err
	}
	hidden, _ := s.isTournamentHidden(r.Context(), tour.ClubID, tour.ID)
	if tour.Status == sqlc.TournamentStatusDraft || hidden {
		return sqlc.Tournament{}, pgx.ErrNoRows
	}
	return tour, nil
}

func (s *Server) buildTeamTies(ctx context.Context, tour sqlc.Tournament, organizer bool) (teamTiesJSON, error) {
	rows, err := s.store.Queries.ListTeamTiesByTournament(ctx, sqlc.ListTeamTiesByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		return teamTiesJSON{}, err
	}
	out := teamTiesJSON{Format: string(tour.Format), Ties: make([]teamTieJSON, 0, len(rows))}
	for _, row := range rows {
		tie, err := s.buildTeamTie(ctx, tour, row, organizer)
		if err != nil {
			return teamTiesJSON{}, err
		}
		out.Ties = append(out.Ties, tie)
	}
	return out, nil
}

func (s *Server) buildTeamTie(ctx context.Context, tour sqlc.Tournament, tie sqlc.TeamTie, organizer bool) (teamTieJSON, error) {
	cfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		return teamTieJSON{}, err
	}
	teamRows, err := s.store.Queries.ListTeamsByTournament(ctx, sqlc.ListTeamsByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		return teamTieJSON{}, err
	}
	teamByID := map[string]teamBriefJSON{}
	for _, row := range teamRows {
		brief := teamBriefJSON{ID: uuidString(row.ID), Name: row.Name}
		if row.Seed.Valid {
			v := int(row.Seed.Int32)
			brief.Seed = &v
		}
		teamByID[brief.ID] = brief
	}
	members, err := s.store.Queries.ListTeamMembersByTournament(ctx, sqlc.ListTeamMembersByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		return teamTieJSON{}, err
	}
	playerName := map[string]lineupPlayerJSON{}
	playerTeam := map[string]string{}
	for _, m := range members {
		id := uuidString(m.PlayerID)
		playerName[id] = lineupPlayerJSON{PlayerID: id, FirstName: m.FirstName, LastName: m.LastName}
		playerTeam[id] = uuidString(m.TeamID)
	}

	out := teamTieJSON{
		ID:                  uuidString(tie.ID),
		BracketKey:          tie.BracketKey,
		Stage:               tie.Stage,
		RoundIndex:          int(tie.RoundIndex),
		RoundLabel:          tie.RoundLabel,
		Position:            int(tie.Position),
		Status:              string(tie.Status),
		HomePoints:          int(tie.HomePoints),
		AwayPoints:          int(tie.AwayPoints),
		Version:             int(tie.Version),
		HomeLineupPublished: tie.HomeLineupAt.Valid,
		AwayLineupPublished: tie.AwayLineupAt.Valid,
		Rubbers:             []teamRubberJSON{},
	}
	if tie.HomeTeamID.Valid {
		if brief, ok := teamByID[uuidString(tie.HomeTeamID)]; ok {
			out.HomeTeam = &brief
		}
	}
	if tie.AwayTeamID.Valid {
		if brief, ok := teamByID[uuidString(tie.AwayTeamID)]; ok {
			out.AwayTeam = &brief
		}
	}
	if tie.WinnerTeamID.Valid {
		out.WinnerTeamID = uuidString(tie.WinnerTeamID)
	}
	if tie.ScheduledAt.Valid {
		ts := tie.ScheduledAt.Time.UTC().Format(time.RFC3339)
		out.ScheduledAt = &ts
	}
	if tie.Court.Valid {
		court := tie.Court.String
		out.Court = &court
	}
	hidden := !organizer && cfg.LineupMode == "blind" && !(tie.HomeLineupAt.Valid && tie.AwayLineupAt.Valid)
	out.LineupHidden = hidden

	rubbers, err := s.store.Queries.ListTeamRubbersByTie(ctx, tie.ID)
	if err != nil {
		return teamTieJSON{}, err
	}
	matchIDs := make([]pgtype.UUID, 0, len(rubbers))
	for _, row := range rubbers {
		if row.MatchID.Valid {
			matchIDs = append(matchIDs, row.MatchID)
		}
	}
	sidesByMatch := map[string]map[int16]sqlc.MatchSide{}
	if len(matchIDs) > 0 {
		sides, err := s.store.Queries.ListMatchSidesByMatchIDs(ctx, matchIDs)
		if err != nil {
			return teamTieJSON{}, err
		}
		for _, side := range sides {
			mid := uuidString(side.MatchID)
			if sidesByMatch[mid] == nil {
				sidesByMatch[mid] = map[int16]sqlc.MatchSide{}
			}
			sidesByMatch[mid][side.Side] = side
		}
	}
	for _, row := range rubbers {
		label := cfg.RubberLabel(int(row.Position) - 1)
		if label == "" {
			if row.Kind == "doubles" {
				label = fmt.Sprintf("Пара %d", row.Position)
			} else {
				label = fmt.Sprintf("Одиночка %d", row.Position)
			}
		}
		item := teamRubberJSON{
			ID:       uuidString(row.ID),
			Position: int(row.Position),
			Kind:     row.Kind,
			Label:    label,
			Home:     []lineupPlayerJSON{},
			Away:     []lineupPlayerJSON{},
		}
		if row.MatchID.Valid {
			item.MatchID = uuidString(row.MatchID)
		}
		item.Status = string(row.MatchStatus.MatchStatus)
		if row.MatchWinnerSide.Valid {
			v := int(row.MatchWinnerSide.Int16)
			item.WinnerSide = &v
		}
		if row.MatchScoreText.Valid {
			text := row.MatchScoreText.String
			item.ScoreText = &text
		}
		if len(row.MatchScoreSets) > 0 && string(row.MatchScoreSets) != "null" {
			item.ScoreSets = json.RawMessage(row.MatchScoreSets)
		}
		if row.MatchScheduledAt.Valid {
			ts := row.MatchScheduledAt.Time.UTC().Format(time.RFC3339)
			item.ScheduledAt = &ts
		}
		if row.MatchCourt.Valid {
			court := row.MatchCourt.String
			item.Court = &court
		}
		if !hidden || organizer {
			homeSide := sidesByMatch[item.MatchID][1]
			awaySide := sidesByMatch[item.MatchID][2]
			home := teams.CoalesceSidePlayers(
				teams.SidePlayers{PlayerID: optionalUUIDString(row.HomePlayerID), PartnerID: optionalUUIDString(row.HomePartnerID)},
				teams.SidePlayers{PlayerID: optionalUUIDString(homeSide.PlayerID), PartnerID: optionalUUIDString(homeSide.PartnerID)},
			)
			away := teams.CoalesceSidePlayers(
				teams.SidePlayers{PlayerID: optionalUUIDString(row.AwayPlayerID), PartnerID: optionalUUIDString(row.AwayPartnerID)},
				teams.SidePlayers{PlayerID: optionalUUIDString(awaySide.PlayerID), PartnerID: optionalUUIDString(awaySide.PartnerID)},
			)
			item.Home = lineupPlayers(parseOptionalPlayerUUID(home.PlayerID), parseOptionalPlayerUUID(home.PartnerID), playerName, playerTeam, tie.HomeTeamID)
			item.Away = lineupPlayers(parseOptionalPlayerUUID(away.PlayerID), parseOptionalPlayerUUID(away.PartnerID), playerName, playerTeam, tie.AwayTeamID)
		}
		out.Rubbers = append(out.Rubbers, item)
	}
	return out, nil
}

func optionalUUIDString(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return uuidString(id)
}

func parseOptionalPlayerUUID(raw string) pgtype.UUID {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pgtype.UUID{}
	}
	id, err := parseUUID(raw)
	if err != nil {
		return pgtype.UUID{}
	}
	return id
}

func lineupPlayers(playerID, partnerID pgtype.UUID, names map[string]lineupPlayerJSON, teamOf map[string]string, teamID pgtype.UUID) []lineupPlayerJSON {
	out := []lineupPlayerJSON{}
	if !playerID.Valid {
		return out
	}
	team := uuidString(teamID)
	add := func(id pgtype.UUID) {
		if !id.Valid {
			return
		}
		key := uuidString(id)
		if teamOf[key] != team {
			return
		}
		if p, ok := names[key]; ok {
			out = append(out, p)
		}
	}
	add(playerID)
	add(partnerID)
	return out
}

func (s *Server) syncTeamTieMatchSides(ctx context.Context, q *sqlc.Queries, tieID pgtype.UUID) error {
	tie, err := q.GetTeamTieByID(ctx, tieID)
	if err != nil {
		return err
	}
	rows, err := q.ListTeamRubbersByTie(ctx, tieID)
	if err != nil {
		return err
	}
	teamRows, err := q.ListTeamsByTournament(ctx, sqlc.ListTeamsByTournamentParams{
		ClubID:       tie.ClubID,
		TournamentID: tie.TournamentID,
	})
	if err != nil {
		return err
	}
	teamName := map[string]string{}
	for _, row := range teamRows {
		teamName[uuidString(row.ID)] = row.Name
	}
	for _, row := range rows {
		if !row.MatchID.Valid {
			continue
		}
		pairs := []struct {
			side    int16
			player  pgtype.UUID
			partner pgtype.UUID
			team    pgtype.UUID
		}{
			{1, row.HomePlayerID, row.HomePartnerID, tie.HomeTeamID},
			{2, row.AwayPlayerID, row.AwayPartnerID, tie.AwayTeamID},
		}
		for _, p := range pairs {
			if !p.player.Valid {
				if _, err := q.ClearMatchSidePlayers(ctx, sqlc.ClearMatchSidePlayersParams{
					MatchID: row.MatchID,
					Side:    p.side,
					Label:   pgtype.Text{String: "TBD", Valid: true},
				}); err != nil {
					return err
				}
				continue
			}
			if _, err := q.UpdateMatchSidePlayers(ctx, sqlc.UpdateMatchSidePlayersParams{
				MatchID:   row.MatchID,
				Side:      p.side,
				PlayerID:  p.player,
				PartnerID: p.partner,
				Seed:      pgtype.Int4{},
				Label:     pgtype.Text{String: teamName[uuidString(p.team)], Valid: true},
				IsBye:     false,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// recalcTeamTie recomputes a tie after any rubber result changes.
func (s *Server) recalcTeamTie(ctx context.Context, matchID, actorID pgtype.UUID) error {
	rubber, err := s.store.Queries.GetTeamRubberByMatchID(ctx, matchID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	tie, err := s.store.Queries.GetTeamTieByID(ctx, rubber.TeamTieID)
	if err != nil {
		return err
	}
	tour, err := s.store.Queries.GetTournamentByID(ctx, tie.TournamentID)
	if err != nil {
		return err
	}
	cfg, err := teams.ParseConfig(tour.TeamConfig)
	if err != nil {
		return err
	}
	rows, err := s.store.Queries.ListTeamRubbersByTie(ctx, tie.ID)
	if err != nil {
		return err
	}
	states := make([]teams.RubberState, 0, len(rows))
	anyLive := false
	for _, row := range rows {
		state := teams.RubberState{Status: string(row.MatchStatus.MatchStatus)}
		if state.Status == "" {
			state.Status = "scheduled"
		}
		if state.Status == "live" {
			anyLive = true
		}
		if row.MatchWinnerSide.Valid {
			state.WinnerSide = row.MatchWinnerSide.Int16
		}
		if len(row.MatchScoreSets) > 0 {
			var sets []teams.SetScore
			if err := json.Unmarshal(row.MatchScoreSets, &sets); err == nil {
				state.Sets = sets
			}
		}
		states = append(states, state)
	}
	st := teams.Evaluate(cfg, states)
	status := sqlc.MatchStatusScheduled
	if st.Completed {
		status = sqlc.MatchStatusCompleted
	} else if anyLive {
		status = sqlc.MatchStatusLive
	}
	var winner pgtype.UUID
	if st.Completed && st.WinnerSide != 0 {
		if st.WinnerSide == 1 {
			winner = tie.HomeTeamID
		} else {
			winner = tie.AwayTeamID
		}
	}
	if err := s.store.Queries.UpdateTeamTieProgress(ctx, sqlc.UpdateTeamTieProgressParams{
		ID:           tie.ID,
		HomePoints:   int32(st.HomePoints),
		AwayPoints:   int32(st.AwayPoints),
		WinnerTeamID: winner,
		Status:       status,
	}); err != nil {
		return err
	}
	if !st.Completed {
		return nil
	}
	if st.WinnerSide != 0 && tie.NextTieID.Valid {
		if err := s.placeTeamInTie(ctx, tie.NextTieID, tie.NextSlot, winner); err != nil {
			return err
		}
	}
	if st.WinnerSide != 0 && tie.LoserNextTieID.Valid {
		loser := tie.AwayTeamID
		if st.WinnerSide == 2 {
			loser = tie.HomeTeamID
		}
		if loser.Valid {
			if err := s.placeTeamInTie(ctx, tie.LoserNextTieID, tie.LoserNextSlot, loser); err != nil {
				return err
			}
		}
	}
	return s.maybeCompleteTeamTournament(ctx, tour, tie, actorID)
}

// maybeCompleteTeamTournament closes the tournament once its decisive tie is
// finished and awards season points to every registered team player.
func (s *Server) maybeCompleteTeamTournament(ctx context.Context, tour sqlc.Tournament, tie sqlc.TeamTie, actorID pgtype.UUID) error {
	if tour.Status == sqlc.TournamentStatusCompleted {
		return nil
	}
	switch tour.Format {
	case sqlc.TournamentFormatRoundRobin:
		open, err := s.store.Queries.CountOpenTeamTiesByTournament(ctx, tour.ID)
		if err != nil {
			return err
		}
		if open > 0 {
			return nil
		}
	default:
		if tie.NextTieID.Valid || tie.Stage == "third_place" {
			return nil
		}
	}
	completed, err := s.store.Queries.CompleteTournamentIfActive(ctx, tour.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if _, err := rating.ApplyTournamentPoints(ctx, s.store, rating.TournamentApplyInput{
		TournamentID: completed.ID,
		Season:       completed.Season,
		Category:     completed.Category,
		Type:         string(completed.Type),
		ActorID:      actorID,
	}); err != nil && !errors.Is(err, rating.ErrConfigNotFound) {
		return err
	}
	return nil
}

func (s *Server) placeTeamInTie(ctx context.Context, tieID pgtype.UUID, slot pgtype.Int2, teamID pgtype.UUID) error {
	if slot.Int16 == 1 {
		return s.store.Queries.SetTeamTieHomeTeam(ctx, sqlc.SetTeamTieHomeTeamParams{ID: tieID, HomeTeamID: teamID})
	}
	return s.store.Queries.SetTeamTieAwayTeam(ctx, sqlc.SetTeamTieAwayTeamParams{ID: tieID, AwayTeamID: teamID})
}

func (s *Server) loadOrganizerTeamTournament(r *http.Request) (sqlc.Tournament, error) {
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return sqlc.Tournament{}, err
	}
	tour, err := s.loadClubTournament(r, id)
	if err != nil {
		return sqlc.Tournament{}, err
	}
	if tour.Type != sqlc.TournamentTypeTeams {
		return sqlc.Tournament{}, errNotTeamTournament
	}
	return tour, nil
}

var errNotTeamTournament = errors.New("not a team tournament")

func writeTeamTournamentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNotTeamTournament):
		writeError(w, http.StatusBadRequest, "validation", "Турнир не является командным")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusNotFound, "not_found", "Турнир не найден")
	default:
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор турнира")
	}
}

func (s *Server) loadTeamTieForOrganizer(r *http.Request) (sqlc.TeamTie, sqlc.Tournament, error) {
	tieID, err := parseUUID(chi.URLParam(r, "tieId"))
	if err != nil {
		return sqlc.TeamTie{}, sqlc.Tournament{}, err
	}
	// Resolve by id first, then authorize via the tournament's club.
	// Header X-Club-Slug is the default tenant only — no global switcher —
	// so filtering the tie by currentClubID 404s cross-club cards
	// («Встреча не найдена»), same class of bug as gallery/visibility.
	tie, err := s.store.Queries.GetTeamTieByID(r.Context(), tieID)
	if err != nil {
		return sqlc.TeamTie{}, sqlc.Tournament{}, err
	}
	tour, err := s.loadClubTournament(r, tie.TournamentID)
	if err != nil {
		return sqlc.TeamTie{}, sqlc.Tournament{}, err
	}
	return tie, tour, nil
}

func writeTeamTieError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusNotFound, "not_found", "Встреча не найдена")
	default:
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор встречи")
	}
}

func teamUUID(e *teams.Entry) pgtype.UUID {
	if e == nil {
		return pgtype.UUID{}
	}
	parsed, err := uuidx.Parse(e.TeamID)
	if err != nil {
		return pgtype.UUID{}
	}
	return parsed
}
