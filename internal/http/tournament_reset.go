package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/matches"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type tournamentResetRequest struct {
	ConfirmPhrase string `json:"confirm_phrase"`
}

func (s *Server) handleResetTournamentBracket(w http.ResponseWriter, r *http.Request) {
	s.handleResetTournament(w, r, matches.ResetScopeBracket)
}

func (s *Server) handleResetTournamentMatches(w http.ResponseWriter, r *http.Request) {
	s.handleResetTournament(w, r, matches.ResetScopeMatches)
}

func (s *Server) handleResetTournamentPlay(w http.ResponseWriter, r *http.Request) {
	s.handleResetTournament(w, r, matches.ResetScopePlay)
}

func (s *Server) handleResetTournament(w http.ResponseWriter, r *http.Request, scope matches.ResetScope) {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор")
		return
	}

	var req tournamentResetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "confirm_required", "Подтвердите сброс: введите название турнира или слово СБРОС")
		return
	}

	tour, err := s.loadClubTournament(r, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Турнир не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить турнир")
		return
	}
	if !matches.ConfirmPhraseOK(req.ConfirmPhrase, tour.Title) {
		writeError(w, http.StatusBadRequest, "confirm_required", "Подтвердите сброс: введите название турнира или слово СБРОС")
		return
	}

	updated, err := matches.ResetTournament(r.Context(), s.store, matches.ResetInput{
		TournamentID: tour.ID,
		ActorID:      actor.ID,
		Scope:        scope,
	})
	if err != nil {
		switch {
		case errors.Is(err, matches.ErrTournamentNotFound):
			writeError(w, http.StatusNotFound, "not_found", "Турнир не найден")
		case errors.Is(err, matches.ErrInvalidResetScope):
			writeError(w, http.StatusBadRequest, "validation", "Некорректный тип сброса")
		default:
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось выполнить сброс")
		}
		return
	}

	s.insertAudit(r, "tournament.reset."+string(scope), "tournament", uuidString(updated.ID), map[string]any{
		"scope":          string(scope),
		"title":          updated.Title,
		"bracket_status": string(updated.BracketStatus),
		"status":         string(updated.Status),
		"confirm":        strings.TrimSpace(req.ConfirmPhrase) == "СБРОС" || strings.TrimSpace(req.ConfirmPhrase) == strings.TrimSpace(tour.Title),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"scope":          string(scope),
		"tournament_id":  uuidString(updated.ID),
		"status":         string(updated.Status),
		"bracket_status": string(updated.BracketStatus),
	})
}
