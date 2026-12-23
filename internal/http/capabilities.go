package httpapi

import (
	"errors"
	"net/http"

	"github.com/Dima201030/ligaBackend/internal/capabilities"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

var capabilityLabels = map[string]string{
	capabilities.Tournaments:   "Турниры",
	capabilities.Scores:        "Счёт матчей",
	capabilities.Brackets:      "Сетка",
	capabilities.Registrations: "Заявки на турнир",
	capabilities.Teams:         "Командные турниры",
	capabilities.Players:       "Игроки",
	capabilities.Identity:      "Слияние аккаунтов",
	capabilities.Files:         "Файлы и обложки",
	capabilities.Ratings:       "Начисление рейтинга",
	capabilities.AnyClub:       "Любой клуб",
	capabilities.ClubSettings:  "Настройки клуба",
	capabilities.ClubContent:   "Контент и ручной рейтинг",
	capabilities.Audit:         "Журнал",
	capabilities.ClubMembers:   "Участники клуба",
	capabilities.Applications:  "Заявки игроков",
	capabilities.CreateClub:    "Создание клуба",
	capabilities.Analytics:     "Аналитика",
	capabilities.Wipe:          "Сброс и удаление",
	capabilities.Secrets:       "Секреты клуба",
}

func (s *Server) requireCapabilityEditor(w http.ResponseWriter, r *http.Request) bool {
	if s.actorIsCapabilityEditor(r) {
		return true
	}
	writeError(w, http.StatusForbidden, "forbidden", "Менять права может только владелец платформы")
	return false
}

func capabilityCatalogJSON() []map[string]string {
	out := make([]map[string]string, 0, len(capabilities.Catalog))
	for _, cap := range capabilities.Catalog {
		out = append(out, map[string]string{"id": cap, "label": capabilityLabels[cap]})
	}
	return out
}

func (s *Server) handleCapabilityCatalog(w http.ResponseWriter, r *http.Request) {
	if !s.requireCapabilityEditor(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"capabilities": capabilityCatalogJSON()})
}

func (s *Server) handleGetPlayerCapabilities(w http.ResponseWriter, r *http.Request) {
	if !s.requireCapabilityEditor(w, r) {
		return
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор")
		return
	}
	user, err := s.store.Queries.GetUserByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Игрок не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить права")
		return
	}
	snap, err := s.loadUserCaps(r.Context(), user.ID, user.Role)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить права")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":      uuidString(user.ID),
		"capabilities": snap.caps,
		"catalog":      capabilityCatalogJSON(),
	})
}

type putCapabilitiesRequest struct {
	Capabilities []string `json:"capabilities"`
}

func (s *Server) handlePutPlayerCapabilities(w http.ResponseWriter, r *http.Request) {
	if !s.requireCapabilityEditor(w, r) {
		return
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор")
		return
	}
	var req putCapabilitiesRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	user, err := s.store.Queries.GetUserByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Игрок не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить права")
		return
	}
	next := capabilities.Normalize(req.Capabilities)
	if err := s.store.Queries.SetUserCapabilities(r.Context(), sqlc.SetUserCapabilitiesParams{
		ID: user.ID, Capabilities: next,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить права")
		return
	}
	s.insertAudit(r, "user.capabilities_update", "user", uuidString(user.ID), map[string]any{
		"capabilities": next,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":      uuidString(user.ID),
		"capabilities": next,
	})
}
