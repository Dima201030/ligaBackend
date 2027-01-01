package httpapi

import (
	"net/http"
	"time"
)

type tournamentMediaJSON struct {
	ID       string                `json:"id"`
	CoverURL *string               `json:"cover_url"`
	Images   []tournamentImageJSON `json:"images"`
}

// handlePublicTournamentMedia returns current cover and gallery URLs so open
// pages can swap a tournament photo without a full reload.
func (s *Server) handlePublicTournamentMedia(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.Queries.ListPlatformPublicTournaments(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить фото турниров")
		return
	}
	hidden, _ := s.hiddenTournamentIDsAll(r.Context())
	imageRows, err := s.store.Pool.Query(r.Context(), `
		SELECT tournament_id::text, id::text, url, created_at
		FROM tournament_images
		ORDER BY tournament_id, sort_order, created_at`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить галерею")
		return
	}
	defer imageRows.Close()

	imagesByTour := map[string][]tournamentImageJSON{}
	for imageRows.Next() {
		var tournamentID, id, url string
		var created time.Time
		if err := imageRows.Scan(&tournamentID, &id, &url, &created); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить галерею")
			return
		}
		if s.switchHidden(r, "tournament_image", id) {
			continue
		}
		imagesByTour[tournamentID] = append(imagesByTour[tournamentID], tournamentImageJSON{
			ID:        id,
			URL:       url,
			CreatedAt: created.UTC().Format(time.RFC3339),
		})
	}
	if err := imageRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить галерею")
		return
	}

	out := make([]tournamentMediaJSON, 0, len(rows))
	for _, row := range rows {
		id := uuidString(row.ID)
		if hidden[id] || s.switchHidden(r, "tournament", id) {
			continue
		}
		images := imagesByTour[id]
		if images == nil {
			images = []tournamentImageJSON{}
		}
		out = append(out, tournamentMediaJSON{
			ID:       id,
			CoverURL: textPtr(row.CoverUrl),
			Images:   images,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"tournaments": out})
}
