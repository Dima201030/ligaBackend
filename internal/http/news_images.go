package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxNewsImages = 12

type newsImageJSON struct {
	ID        string `json:"id"`
	FileID    string `json:"file_id,omitempty"`
	URL       string `json:"url"`
	CreatedAt string `json:"created_at"`
}

// listNewsImages returns the gallery of a publication, oldest first.
func (s *Server) listNewsImages(r *http.Request, postID pgtype.UUID) ([]newsImageJSON, error) {
	rows, err := s.store.Pool.Query(r.Context(), `
		SELECT id, file_id, url, created_at
		FROM news_post_images
		WHERE club_id = $1 AND post_id = $2
		ORDER BY sort_order, created_at`, s.currentClubID(r), postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]newsImageJSON, 0, 4)
	for rows.Next() {
		var id, url string
		var fileID pgtype.UUID
		var created time.Time
		if err := rows.Scan(&id, &fileID, &url, &created); err != nil {
			return nil, err
		}
		item := newsImageJSON{ID: id, URL: url, CreatedAt: created.UTC().Format(time.RFC3339)}
		if fileID.Valid {
			item.FileID = uuidString(fileID)
		}
		if s.switchHidden(r, "news_image", item.ID) {
			continue
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Server) newsWithImages(r *http.Request, row sqlc.NewsPost) newsJSON {
	item := newsFromRow(row)
	images, err := s.listNewsImages(r, row.ID)
	if err == nil {
		item.Images = images
	}
	if item.Images == nil {
		item.Images = []newsImageJSON{}
	}
	return item
}

func (s *Server) handleUploadNewsImage(w http.ResponseWriter, r *http.Request) {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	if s.files == nil {
		writeError(w, http.StatusServiceUnavailable, "uploads_disabled", "Загрузка файлов недоступна")
		return
	}
	postID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор публикации")
		return
	}
	if _, err := s.loadClubNews(r, postID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Публикация не найдена")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить публикацию")
		return
	}

	var count int64
	if err := s.store.Pool.QueryRow(r.Context(),
		`SELECT count(*) FROM news_post_images WHERE club_id = $1 AND post_id = $2`,
		s.currentClubID(r), postID).Scan(&count); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить галерею")
		return
	}
	if count >= int64(maxNewsImages) {
		writeError(w, http.StatusConflict, "limit_reached", "У публикации уже максимальное число фотографий")
		return
	}

	fileRow, url, err := s.uploadAndCreate(r, actor.ID, s.currentClubID(r))
	if err != nil {
		mapUploadError(w, err)
		return
	}

	var id string
	var created time.Time
	err = s.store.Pool.QueryRow(r.Context(), `
		INSERT INTO news_post_images (club_id, post_id, file_id, url, sort_order)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at`,
		s.currentClubID(r), postID, fileRow.ID, url, count).Scan(&id, &created)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить фотографию")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"image": newsImageJSON{
			ID:        id,
			FileID:    uuidString(fileRow.ID),
			URL:       url,
			CreatedAt: created.UTC().Format(time.RFC3339),
		},
	})
}

func (s *Server) handleDeleteNewsImage(w http.ResponseWriter, r *http.Request) {
	postID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор публикации")
		return
	}
	imageID, err := parseUUID(chi.URLParam(r, "imageID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор фотографии")
		return
	}
	tag, err := s.store.Pool.Exec(r.Context(),
		`DELETE FROM news_post_images WHERE club_id = $1 AND post_id = $2 AND id = $3`,
		s.currentClubID(r), postID, imageID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось удалить фотографию")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not_found", "Фотография не найдена")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleClearNewsCover(w http.ResponseWriter, r *http.Request) {
	postID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор публикации")
		return
	}
	tag, err := s.store.Pool.Exec(r.Context(),
		`UPDATE news_posts SET cover_file_id = NULL, cover_url = NULL, updated_at = now()
		 WHERE club_id = $1 AND id = $2`,
		s.currentClubID(r), postID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось удалить обложку")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not_found", "Публикация не найдена")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cover_url": nil})
}
