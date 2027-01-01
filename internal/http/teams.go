package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/teams"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type teamMemberJSON struct {
	PlayerID  string  `json:"playerId"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	Slug      string  `json:"slug"`
	Level     string  `json:"level"`
	Rating    float64 `json:"rating"`
	Role      string  `json:"role"`
}

type teamJSON struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Seed      *int             `json:"seed,omitempty"`
	CaptainID string           `json:"captainId,omitempty"`
	Status    string           `json:"status"`
	Members   []teamMemberJSON `json:"members"`
}

type teamsListJSON struct {
	Teams []teamJSON `json:"teams"`
}

type createTeamRequest struct {
	Name string `json:"name"`
	Seed *int   `json:"seed"`
}

type updateTeamRequest struct {
	Name      string `json:"name"`
	Seed      *int   `json:"seed"`
	CaptainID string `json:"captainId"`
	Status    string `json:"status"`
}

type teamMemberRequest struct {
	PlayerID string `json:"playerId"`
	Role     string `json:"role"`
}

func (s *Server) handleListOrganizerTeams(w http.ResponseWriter, r *http.Request) {
	tournamentID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор турнира")
		return
	}
	tour, err := s.loadClubTournament(r, tournamentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Турнир не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить турнир")
		return
	}
	teams, err := s.store.Queries.ListTeamsByTournament(r.Context(), sqlc.ListTeamsByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить команды")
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
	byTeam := make(map[string][]teamMemberJSON)
	for _, row := range members {
		key := uuidString(row.TeamID)
		byTeam[key] = append(byTeam[key], teamMemberJSON{
			PlayerID:  uuidString(row.PlayerID),
			FirstName: row.FirstName,
			LastName:  row.LastName,
			Slug:      row.Slug,
			Level:     row.Level,
			Rating:    row.Rating,
			Role:      row.Role,
		})
	}
	out := teamsListJSON{Teams: make([]teamJSON, 0, len(teams))}
	for _, team := range teams {
		if s.switchHidden(r, "team", uuidString(team.ID)) {
			continue
		}
		out.Teams = append(out.Teams, teamFromRow(team, byTeam[uuidString(team.ID)]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	tournamentID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор турнира")
		return
	}
	tour, err := s.loadClubTournament(r, tournamentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Турнир не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить турнир")
		return
	}
	if tour.Type != sqlc.TournamentTypeTeams {
		writeError(w, http.StatusBadRequest, "validation", "Команды доступны только для матчевой встречи")
		return
	}
	var req createTeamRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 80 {
		writeError(w, http.StatusBadRequest, "validation", "Название команды должно быть от 1 до 80 символов")
		return
	}
	var seed pgtype.Int4
	if req.Seed != nil {
		if *req.Seed < 1 {
			writeError(w, http.StatusBadRequest, "validation", "Посев должен быть положительным числом")
			return
		}
		seed = pgtype.Int4{Int32: int32(*req.Seed), Valid: true}
	}
	team, err := s.store.Queries.CreateTeam(r.Context(), sqlc.CreateTeamParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
		Name:         name,
		Seed:         seed,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "name_taken", "Команда с таким названием уже есть")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать команду")
		return
	}
	writeJSON(w, http.StatusCreated, teamFromRow(team, nil))
}

func (s *Server) handleUpdateTeam(w http.ResponseWriter, r *http.Request) {
	team, tour, err := s.loadTeamForOrganizer(r)
	if err != nil {
		writeTeamLoadError(w, err)
		return
	}
	var req updateTeamRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 80 {
		writeError(w, http.StatusBadRequest, "validation", "Название команды должно быть от 1 до 80 символов")
		return
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "withdrawn" {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный статус команды")
		return
	}
	var seed pgtype.Int4
	if req.Seed != nil {
		if *req.Seed < 1 {
			writeError(w, http.StatusBadRequest, "validation", "Посев должен быть положительным числом")
			return
		}
		seed = pgtype.Int4{Int32: int32(*req.Seed), Valid: true}
	}
	var captain pgtype.UUID
	if raw := strings.TrimSpace(req.CaptainID); raw != "" {
		parsed, err := parseUUID(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор капитана")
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
		found := false
		for _, member := range members {
			if uuidString(member.TeamID) == uuidString(team.ID) && uuidString(member.PlayerID) == raw {
				found = true
				break
			}
		}
		if !found {
			writeError(w, http.StatusBadRequest, "validation", "Капитан должен входить в состав команды")
			return
		}
		captain = parsed
	}
	updated, err := s.store.Queries.UpdateTeam(r.Context(), sqlc.UpdateTeamParams{
		ClubID:    tour.ClubID,
		ID:        team.ID,
		Name:      name,
		Seed:      seed,
		CaptainID: captain,
		Status:    status,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "name_taken", "Команда с таким названием уже есть")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось обновить команду")
		return
	}
	if status == "withdrawn" && team.Status != "withdrawn" {
		if err := s.withdrawTeamFromTies(r, updated, tour); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Команда снята, но не удалось закрыть встречи")
			return
		}
	}
	members, _ := s.store.Queries.ListTeamMembersByTournament(r.Context(), sqlc.ListTeamMembersByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	list := make([]teamMemberJSON, 0, len(members))
	for _, row := range members {
		if uuidString(row.TeamID) != uuidString(team.ID) {
			continue
		}
		list = append(list, teamMemberJSON{
			PlayerID:  uuidString(row.PlayerID),
			FirstName: row.FirstName,
			LastName:  row.LastName,
			Slug:      row.Slug,
			Level:     row.Level,
			Rating:    row.Rating,
			Role:      row.Role,
		})
	}
	writeJSON(w, http.StatusOK, teamFromRow(updated, list))
}

// withdrawTeamFromTies awards technical wins for every unfinished tie of a
// withdrawn team and recalculates the bracket.
func (s *Server) withdrawTeamFromTies(r *http.Request, team sqlc.Team, tour sqlc.Tournament) error {
	ctx := r.Context()
	actor := auth.UserFromContext(ctx)
	var actorID pgtype.UUID
	if actor != nil {
		actorID = actor.ID
	}
	ties, err := s.store.Queries.ListTeamTiesByTournament(ctx, sqlc.ListTeamTiesByTournamentParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
	})
	if err != nil {
		return err
	}
	for _, tie := range ties {
		if tie.Status == sqlc.MatchStatusCompleted || tie.Status == sqlc.MatchStatusCancelled {
			continue
		}
		if !tie.HomeTeamID.Valid || !tie.AwayTeamID.Valid {
			continue
		}
		var winnerSide int16
		switch {
		case uuidString(tie.HomeTeamID) == uuidString(team.ID):
			winnerSide = 2
		case uuidString(tie.AwayTeamID) == uuidString(team.ID):
			winnerSide = 1
		default:
			continue
		}
		if err := s.store.Queries.WalkoverTeamTieRubbers(ctx, sqlc.WalkoverTeamTieRubbersParams{
			TeamTieID:  tie.ID,
			WinnerSide: pgtype.Int2{Int16: winnerSide, Valid: true},
		}); err != nil {
			return err
		}
		rubbers, err := s.store.Queries.ListTeamRubbersByTie(ctx, tie.ID)
		if err != nil {
			return err
		}
		for _, row := range rubbers {
			if row.MatchID.Valid {
				if err := s.recalcTeamTie(ctx, row.MatchID, actorID); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

func (s *Server) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	team, tour, err := s.loadTeamForOrganizer(r)
	if err != nil {
		writeTeamLoadError(w, err)
		return
	}
	count, err := s.store.Queries.CountTeamTiesByTeam(r.Context(), team.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить встречи")
		return
	}
	if count > 0 {
		writeError(w, http.StatusConflict, "has_ties", "Сначала удалите сетку командных встреч")
		return
	}
	if err := s.store.Queries.DeleteTeam(r.Context(), sqlc.DeleteTeamParams{
		ClubID: tour.ClubID,
		ID:     team.ID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось удалить команду")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAddTeamMember(w http.ResponseWriter, r *http.Request) {
	team, tour, err := s.loadTeamForOrganizer(r)
	if err != nil {
		writeTeamLoadError(w, err)
		return
	}
	var req teamMemberRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	playerID, err := parseUUID(strings.TrimSpace(req.PlayerID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор игрока")
		return
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = "main"
	}
	if role != "main" && role != "reserve" {
		writeError(w, http.StatusBadRequest, "validation", "Роль должна быть main или reserve")
		return
	}
	if _, err := s.store.Queries.GetConfirmedRegistrationPlayer(r.Context(), sqlc.GetConfirmedRegistrationPlayerParams{
		TournamentID: tour.ID,
		PlayerID:     playerID,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusBadRequest, "validation", "Игрок не подтверждён в этом турнире")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить заявку игрока")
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
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить состав")
		return
	}
	rosterSize := 0
	for _, m := range members {
		if uuidString(m.TeamID) == uuidString(team.ID) {
			rosterSize++
		}
	}
	if rosterSize >= cfg.RosterMax {
		writeError(w, http.StatusConflict, "roster_full", "В команде уже максимальный состав по регламенту")
		return
	}
	member, err := s.store.Queries.AddTeamMember(r.Context(), sqlc.AddTeamMemberParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
		TeamID:       team.ID,
		PlayerID:     playerID,
		Role:         role,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "player_taken", "Игрок уже входит в команду этого турнира")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось добавить игрока")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"id":       uuidString(member.ID),
		"teamId":   uuidString(member.TeamID),
		"playerId": uuidString(member.PlayerID),
		"role":     member.Role,
	})
}

func (s *Server) handleRemoveTeamMember(w http.ResponseWriter, r *http.Request) {
	team, tour, err := s.loadTeamForOrganizer(r)
	if err != nil {
		writeTeamLoadError(w, err)
		return
	}
	playerID, err := parseUUID(chi.URLParam(r, "playerId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор игрока")
		return
	}
	if team.CaptainID.Valid && uuidString(team.CaptainID) == uuidString(playerID) {
		writeError(w, http.StatusConflict, "is_captain", "Сначала назначьте другого капитана")
		return
	}
	assigned, err := s.store.Queries.CountTeamRubberAssignmentsForPlayer(r.Context(), sqlc.CountTeamRubberAssignmentsForPlayerParams{
		ClubID:       tour.ClubID,
		TournamentID: tour.ID,
		PlayerID:     playerID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить расстановку")
		return
	}
	if assigned > 0 {
		writeError(w, http.StatusConflict, "player_in_lineup", "Игрок уже назначен на мини-матчи. Сначала замените его в расстановке")
		return
	}
	if err := s.store.Queries.RemoveTeamMember(r.Context(), sqlc.RemoveTeamMemberParams{
		ClubID:   tour.ClubID,
		TeamID:   team.ID,
		PlayerID: playerID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось убрать игрока")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) loadTeamForOrganizer(r *http.Request) (sqlc.Team, sqlc.Tournament, error) {
	teamID, err := parseUUID(chi.URLParam(r, "teamId"))
	if err != nil {
		return sqlc.Team{}, sqlc.Tournament{}, err
	}
	team, err := s.store.Queries.GetTeamByID(r.Context(), teamID)
	if err != nil {
		return sqlc.Team{}, sqlc.Tournament{}, err
	}
	tour, err := s.loadClubTournament(r, team.TournamentID)
	if err != nil {
		return sqlc.Team{}, sqlc.Tournament{}, err
	}
	return team, tour, nil
}

func writeTeamLoadError(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "Команда не найдена")
		return
	}
	writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор команды")
}

func teamFromRow(team sqlc.Team, members []teamMemberJSON) teamJSON {
	out := teamJSON{
		ID:        uuidString(team.ID),
		Name:      team.Name,
		Status:    team.Status,
		CaptainID: uuidString(team.CaptainID),
		Members:   members,
	}
	if out.Members == nil {
		out.Members = []teamMemberJSON{}
	}
	if team.Seed.Valid {
		seed := int(team.Seed.Int32)
		out.Seed = &seed
	}
	return out
}
