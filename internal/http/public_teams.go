package httpapi

import (
	"errors"
	"net/http"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
)

func (s *Server) handleListPublicTeams(w http.ResponseWriter, r *http.Request) {
	tour, err := s.loadPublicTournament(r)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Турнир не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить турнир")
		return
	}
	if tour.Type != sqlc.TournamentTypeTeams {
		writeError(w, http.StatusNotFound, "not_found", "Турнир не найден")
		return
	}
	teamsRows, err := s.store.Queries.ListTeamsByTournament(r.Context(), sqlc.ListTeamsByTournamentParams{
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
	byTeam := map[string][]teamMemberJSON{}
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
	out := teamsListJSON{Teams: make([]teamJSON, 0, len(teamsRows))}
	for _, row := range teamsRows {
		if row.Status != "active" || s.switchHidden(r, "team", uuidString(row.ID)) {
			continue
		}
		out.Teams = append(out.Teams, teamFromRow(row, byTeam[uuidString(row.ID)]))
	}
	writeJSON(w, http.StatusOK, out)
}
