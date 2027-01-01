package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Dima201030/ligaBackend/internal/clubs"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/limits"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type clubCourtJSON struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Surface   string `json:"surface"`
	SortOrder int32  `json:"sort_order"`
}

func clubCourtFromRow(row sqlc.ClubCourt) clubCourtJSON {
	return clubCourtJSON{
		ID:        uuidString(row.ID),
		Name:      row.Name,
		Surface:   string(row.Surface),
		SortOrder: row.SortOrder,
	}
}

func validateCourtName(name string) string {
	n := strings.TrimSpace(name)
	lenN := utf8.RuneCountInString(n)
	if lenN < 1 {
		return "Укажите название корта"
	}
	if lenN > 80 {
		return "Название корта слишком длинное — максимум 80 символов"
	}
	return ""
}

func (s *Server) writeClubCourts(w http.ResponseWriter, r *http.Request, status int, rows []sqlc.ClubCourt) {
	out := make([]clubCourtJSON, 0, len(rows))
	for _, row := range rows {
		if s.switchHidden(r, "court", uuidString(row.ID)) {
			continue
		}
		out = append(out, clubCourtFromRow(row))
	}
	writeJSON(w, status, map[string]any{"courts": out})
}

// GET /api/clubs/{slug}/courts — public courts for an active club.
func (s *Server) handleListPublicClubCourts(w http.ResponseWriter, r *http.Request) {
	slug := clubs.NormalizeSlug(chi.URLParam(r, "slug"))
	if slug == "" {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный slug клуба")
		return
	}
	club, err := s.store.Queries.GetActiveClubBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Клуб не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить клуб")
		return
	}
	if s.switchHidden(r, "club", uuidString(club.ID)) {
		writeError(w, http.StatusNotFound, "not_found", "Клуб не найден")
		return
	}
	rows, err := s.store.Queries.ListClubCourts(r.Context(), club.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить корты")
		return
	}
	s.writeClubCourts(w, r, http.StatusOK, rows)
}

// GET /api/organizer/courts — courts of the current tenant club (owner).
func (s *Server) handleListOrganizerCourts(w http.ResponseWriter, r *http.Request) {
	if _, err := s.requireClubContentRole(r); s.writeClubContentRoleError(w, err) {
		return
	}
	rows, err := s.store.Queries.ListClubCourts(r.Context(), s.currentClubID(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить корты")
		return
	}
	s.writeClubCourts(w, r, http.StatusOK, rows)
}

type courtWriteRequest struct {
	Name      *string `json:"name"`
	Surface   *string `json:"surface"`
	SortOrder *int32  `json:"sort_order"`
}

// POST /api/organizer/courts
func (s *Server) handleCreateOrganizerCourt(w http.ResponseWriter, r *http.Request) {
	if _, err := s.requireClubContentRole(r); s.writeClubContentRoleError(w, err) {
		return
	}
	var req courtWriteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	if req.Name == nil {
		writeError(w, http.StatusBadRequest, "validation", "Укажите название корта")
		return
	}
	name := strings.TrimSpace(*req.Name)
	if msg := validateCourtName(name); msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	surface := sqlc.SurfaceTypeHard
	if req.Surface != nil {
		parsed, ok := parseSurface(*req.Surface)
		if !ok {
			writeError(w, http.StatusBadRequest, "validation", "Укажите покрытие: hard, clay, grass или carpet")
			return
		}
		surface = parsed
	}
	sortOrder := int32(0)
	if req.SortOrder != nil {
		if *req.SortOrder < 0 || *req.SortOrder > 1000 {
			writeError(w, http.StatusBadRequest, "validation", "Порядок должен быть от 0 до 1000")
			return
		}
		sortOrder = *req.SortOrder
	}

	count, err := s.store.Queries.CountClubCourts(r.Context(), s.currentClubID(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать корт")
		return
	}
	if count >= int32(limits.MaxCourtsPerClub) {
		writeError(w, http.StatusBadRequest, "validation",
			fmt.Sprintf("Слишком много кортов в клубе — максимум %d", limits.MaxCourtsPerClub))
		return
	}

	row, err := s.store.Queries.CreateClubCourt(r.Context(), sqlc.CreateClubCourtParams{
		ClubID:    s.currentClubID(r),
		Name:      name,
		Surface:   surface,
		SortOrder: sortOrder,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "name_taken", "Корт с таким названием уже есть")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать корт")
		return
	}
	s.insertAudit(r, "court.create", "court", uuidString(row.ID), map[string]any{
		"name":    row.Name,
		"surface": string(row.Surface),
	})
	writeJSON(w, http.StatusCreated, map[string]any{"court": clubCourtFromRow(row)})
}

// PATCH /api/organizer/courts/{id}
func (s *Server) handlePatchOrganizerCourt(w http.ResponseWriter, r *http.Request) {
	if _, err := s.requireClubContentRole(r); s.writeClubContentRoleError(w, err) {
		return
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор")
		return
	}
	existing, err := s.store.Queries.GetClubCourtByID(r.Context(), sqlc.GetClubCourtByIDParams{
		ID:     id,
		ClubID: s.currentClubID(r),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Корт не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить корт")
		return
	}

	var req courtWriteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	if req.Name == nil && req.Surface == nil && req.SortOrder == nil {
		writeError(w, http.StatusBadRequest, "validation", "Укажите name, surface или sort_order")
		return
	}

	name := existing.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if msg := validateCourtName(name); msg != "" {
			writeError(w, http.StatusBadRequest, "validation", msg)
			return
		}
	}
	surface := existing.Surface
	if req.Surface != nil {
		parsed, ok := parseSurface(*req.Surface)
		if !ok {
			writeError(w, http.StatusBadRequest, "validation", "Укажите покрытие: hard, clay, grass или carpet")
			return
		}
		surface = parsed
	}
	sortOrder := existing.SortOrder
	if req.SortOrder != nil {
		if *req.SortOrder < 0 || *req.SortOrder > 1000 {
			writeError(w, http.StatusBadRequest, "validation", "Порядок должен быть от 0 до 1000")
			return
		}
		sortOrder = *req.SortOrder
	}

	row, err := s.store.Queries.UpdateClubCourt(r.Context(), sqlc.UpdateClubCourtParams{
		ID:        id,
		ClubID:    s.currentClubID(r),
		Name:      name,
		Surface:   surface,
		SortOrder: sortOrder,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "name_taken", "Корт с таким названием уже есть")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить корт")
		return
	}
	s.insertAudit(r, "court.update", "court", uuidString(row.ID), map[string]any{
		"name":    row.Name,
		"surface": string(row.Surface),
	})
	writeJSON(w, http.StatusOK, map[string]any{"court": clubCourtFromRow(row)})
}

// DELETE /api/organizer/courts/{id}
func (s *Server) handleDeleteOrganizerCourt(w http.ResponseWriter, r *http.Request) {
	if _, err := s.requireClubContentRole(r); s.writeClubContentRoleError(w, err) {
		return
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор")
		return
	}
	_, err = s.store.Queries.GetClubCourtByID(r.Context(), sqlc.GetClubCourtByIDParams{
		ID:     id,
		ClubID: s.currentClubID(r),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Корт не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось удалить корт")
		return
	}
	if err := s.store.Queries.DeleteClubCourt(r.Context(), sqlc.DeleteClubCourtParams{
		ID:     id,
		ClubID: s.currentClubID(r),
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось удалить корт")
		return
	}
	s.insertAudit(r, "court.delete", "court", uuidString(id), map[string]any{})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
