package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	profileCityMax         = 80
	profileBioMax          = 800
	profileFavoriteClubMax = 80
	profilePlayingStyleMax = 120
)

type updateNotificationsRequest struct {
	Tournaments *bool `json:"tournaments"`
	Reminders   *bool `json:"reminders"`
	Results     *bool `json:"results"`
	News        *bool `json:"news"`
}

type updateMeRequest struct {
	FirstName    *string `json:"first_name"`
	LastName     *string `json:"last_name"`
	Email        *string `json:"email"`
	Phone        *string `json:"phone"`
	Level        *string `json:"level"`
	Category     *string `json:"category"`
	Gender       *string `json:"gender"`
	BirthDate    *string `json:"birth_date"`
	City         *string `json:"city"`
	Bio          *string `json:"bio"`
	FavoriteClub *string `json:"favorite_club"`
	PlayingStyle *string `json:"playing_style"`
}

func lockedProfileFieldPresent(req updateMeRequest) bool {
	return req.FirstName != nil || req.LastName != nil || req.Email != nil || req.Phone != nil ||
		req.Level != nil || req.Category != nil || req.Gender != nil || req.BirthDate != nil
}

func optionalProfileText(value *string, max int, label string) (pgtype.Text, string) {
	if value == nil {
		return pgtype.Text{}, ""
	}
	trimmed := strings.TrimSpace(*value)
	if utf8.RuneCountInString(trimmed) > max {
		return pgtype.Text{}, label + " слишком длинное"
	}
	return pgtype.Text{String: trimmed, Valid: true}, ""
}

// handleUpdateMe lets a signed-in player change optional public notes.
// Full name, category, email and phone stay organizer-only.
func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	var req updateMeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	if lockedProfileFieldPresent(req) {
		writeError(w, http.StatusForbidden, "profile_readonly",
			"Изменение профиля недоступно. Имя, категорию, email и телефон меняет организатор.")
		return
	}
	if req.City == nil && req.Bio == nil && req.FavoriteClub == nil && req.PlayingStyle == nil {
		writeError(w, http.StatusBadRequest, "validation", "Нет полей для обновления")
		return
	}

	city, msg := optionalProfileText(req.City, profileCityMax, "Город")
	if msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	bio, msg := optionalProfileText(req.Bio, profileBioMax, "Описание")
	if msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	favoriteClub, msg := optionalProfileText(req.FavoriteClub, profileFavoriteClubMax, "Любимый клуб")
	if msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	playingStyle, msg := optionalProfileText(req.PlayingStyle, profilePlayingStyleMax, "Стиль игры")
	if msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}

	prof, err := s.store.Queries.UpdateMyPublicProfile(r.Context(), sqlc.UpdateMyPublicProfileParams{
		City:         city,
		Bio:          bio,
		FavoriteClub: favoriteClub,
		PlayingStyle: playingStyle,
		UserID:       user.ID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Профиль не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить профиль")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile": meProfileFromRow(prof),
	})
}

func (s *Server) handleGetMyNotifications(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	prof, err := s.store.Queries.GetProfileByUserID(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Профиль не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить профиль")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"notifications": decodeNotificationPrefs(prof.NotificationPrefs),
	})
}

func (s *Server) handleUpdateMyNotifications(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	var req updateNotificationsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	if req.Tournaments == nil && req.Reminders == nil && req.Results == nil && req.News == nil {
		writeError(w, http.StatusBadRequest, "validation", "Нет полей для обновления")
		return
	}

	prof, err := s.store.Queries.GetProfileByUserID(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Профиль не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить профиль")
		return
	}

	merged, err := mergeNotificationPrefs(decodeNotificationPrefs(prof.NotificationPrefs), map[string]*bool{
		"tournaments": req.Tournaments,
		"reminders":   req.Reminders,
		"results":     req.Results,
		"news":        req.News,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректные настройки уведомлений")
		return
	}
	raw, err := encodeNotificationPrefs(merged)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить настройки")
		return
	}
	row, err := s.store.Queries.UpdateNotificationPrefs(r.Context(), sqlc.UpdateNotificationPrefsParams{
		UserID:            user.ID,
		NotificationPrefs: raw,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить настройки")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"notifications": decodeNotificationPrefs(row.NotificationPrefs),
	})
}

func meProfileFromRow(prof sqlc.Profile) meProfileJSON {
	var verifiedAt *string
	if ts := formatTS(prof.VerifiedAt); ts != "" {
		verifiedAt = &ts
	}
	return meProfileJSON{
		Slug:               prof.Slug,
		City:               prof.City,
		Bio:                prof.Bio,
		FavoriteClub:       prof.FavoriteClub,
		PlayingStyle:       prof.PlayingStyle,
		AvatarURL:          textPtr(prof.AvatarUrl),
		Status:             prof.PlayerStatus,
		BirthDate:          formatDate(prof.BirthDate),
		VerificationStatus: string(prof.VerificationStatus),
		VerifiedAt:         verifiedAt,
		Rating:             round1(prof.Rating),
		Points:             prof.Points,
		SinglesPoints:      prof.SinglesPoints,
		DoublesPoints:      prof.DoublesPoints,
		MatchesPlayed:      prof.MatchesPlayed,
		Wins:               prof.Wins,
		Losses:             prof.Losses,
		MemberSince:        formatTS(prof.CreatedAt),
	}
}
