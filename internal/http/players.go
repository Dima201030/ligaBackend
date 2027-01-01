package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/Dima201030/ligaBackend/internal/limits"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type playerJSON struct {
	ID                 string  `json:"id"`
	Slug               string  `json:"slug"`
	FirstName          string  `json:"first_name"`
	LastName           string  `json:"last_name"`
	Level              string  `json:"level"`
	Category           string  `json:"category"`
	Gender             *string `json:"gender,omitempty"`
	City               string  `json:"city"`
	Bio                string  `json:"bio"`
	FavoriteClub       string  `json:"favorite_club"`
	PlayingStyle       string  `json:"playing_style"`
	AvatarURL          *string `json:"avatar_url,omitempty"`
	Status             string  `json:"status"`
	BirthDate          *string `json:"birth_date,omitempty"`
	VerificationStatus string  `json:"verification_status,omitempty"`
	VerifiedAt         *string `json:"verified_at,omitempty"`
	Rating             float64 `json:"rating"`
	Points             int32   `json:"points"`
	SinglesPoints      int32   `json:"singles_points"`
	DoublesPoints      int32   `json:"doubles_points"`
	MatchesPlayed      int32   `json:"matches_played"`
	Wins               int32   `json:"wins"`
	Losses             int32   `json:"losses"`
	Provisional        bool    `json:"provisional"`
	Email              string  `json:"email,omitempty"`
	Phone              *string `json:"phone,omitempty"`
	UserStatus         string  `json:"user_status,omitempty"`
	Role               string  `json:"role,omitempty"`
	MemberSince        string  `json:"member_since,omitempty"`
	IsPlaceholder      bool    `json:"is_placeholder,omitempty"`
}

func (s *Server) handleListPublicPlayers(w http.ResponseWriter, r *http.Request) {
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := queryInt(r, "limit", 50, 1, 200)
	offset := queryInt(r, "offset", 0, 0, 100000)

	rows, err := s.store.Queries.ListPublicPlayers(r.Context(), sqlc.ListPublicPlayersParams{

		ClubID: s.currentClubID(r), Category: optionalText(category),
		Query:       optionalText(query),
		LimitCount:  int32(limit),
		OffsetCount: int32(offset),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить игроков")
		return
	}
	out := make([]playerJSON, 0, len(rows))
	for _, row := range rows {
		item := publicPlayerFromRow(row)
		if s.switchHidden(r, "player", item.ID) {
			continue
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"players": out})
}

func (s *Server) handleGetPublicPlayer(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	row, err := s.store.Queries.GetPublicPlayerBySlug(r.Context(), sqlc.GetPublicPlayerBySlugParams{ClubID: s.currentClubID(r), Slug: slug})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Игрок не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить игрока")
		return
	}
	detail := publicPlayerDetail(row)
	if s.rejectHidden(w, r, "player", detail.ID, "Игрок не найден") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"player": detail})
}

func (s *Server) handlePublicPlayerMatches(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	player, err := s.store.Queries.GetPublicPlayerBySlug(r.Context(), sqlc.GetPublicPlayerBySlugParams{ClubID: s.currentClubID(r), Slug: slug})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Игрок не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить матчи")
		return
	}
	if s.rejectHidden(w, r, "player", uuidString(player.ID), "Игрок не найден") {
		return
	}
	ids, err := s.store.Queries.ListMatchIDsByPlayer(r.Context(), player.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить матчи")
		return
	}
	loaded, err := s.loadMatchesByIDs(r, ids)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить матчи")
		return
	}
	clubID := s.currentClubID(r)
	tournaments := map[string]sqlc.Tournament{}
	out := make([]matchJSON, 0, len(loaded))
	for _, match := range loaded {
		tourID, err := parseUUID(match.TournamentID)
		if err != nil {
			continue
		}
		key := match.TournamentID
		tour, ok := tournaments[key]
		if !ok {
			loadedTour, err := s.store.Queries.GetTournamentByID(r.Context(), tourID)
			if err != nil {
				continue
			}
			tournaments[key] = loadedTour
			tour = loadedTour
		}
		if !uuidEqual(tour.ClubID, clubID) || tour.Status == sqlc.TournamentStatusDraft {
			continue
		}
		if tour.BracketStatus != sqlc.BracketStatusPublished {
			continue
		}
		if s.switchHidden(r, "tournament", uuidString(tour.ID)) || s.switchHidden(r, "match", match.ID) {
			continue
		}
		match.TournamentSlug = tour.Slug
		match.TournamentTitle = tour.Title
		match.TournamentType = string(tour.Type)
		match.TournamentStatus = string(tour.Status)
		out = append(out, match)
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": out})
}

func (s *Server) handleListOrganizerPlayers(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	limit := queryInt(r, "limit", 100, 1, 500)
	offset := queryInt(r, "offset", 0, 0, 100000)

	rows, err := s.store.Queries.ListAllOrganizerPlayers(r.Context(), sqlc.ListAllOrganizerPlayersParams{
		UserStatus:  optionalText(status),
		Category:    optionalText(category),
		LimitCount:  int32(limit),
		OffsetCount: int32(offset),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить игроков")
		return
	}
	out := make([]playerJSON, 0, len(rows))
	for _, row := range rows {
		item := organizerPlayerFromAllRow(row)
		if s.switchHidden(r, "player", item.ID) {
			continue
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"players": out})
}

type updatePlayerRequest struct {
	FirstName    *string `json:"first_name"`
	LastName     *string `json:"last_name"`
	Level        *string `json:"level"`
	Gender       *string `json:"gender"`
	City         *string `json:"city"`
	Bio          *string `json:"bio"`
	AvatarURL    *string `json:"avatar_url"`
	PlayerStatus *string `json:"player_status"`
	BirthDate    *string `json:"birth_date"`
}

func (s *Server) handleUpdateOrganizerPlayer(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный идентификатор")
		return
	}
	var req updatePlayerRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	namePatch := req.FirstName != nil || req.LastName != nil
	var firstName, lastName string
	if namePatch {
		if req.FirstName == nil || req.LastName == nil {
			writeError(w, http.StatusBadRequest, "validation", "Укажите и имя, и фамилию")
			return
		}
		firstName = strings.TrimSpace(*req.FirstName)
		lastName = strings.TrimSpace(*req.LastName)
		if firstName == "" || lastName == "" {
			writeError(w, http.StatusBadRequest, "validation", "Имя и фамилия не могут быть пустыми")
			return
		}
	}
	if req.Level != nil && !auth.ValidLevel(strings.TrimSpace(*req.Level)) {
		writeError(w, http.StatusBadRequest, "validation", "Некорректная категория")
		return
	}
	if req.PlayerStatus != nil {
		switch strings.TrimSpace(*req.PlayerStatus) {
		case "active", "blocked", "archived":
		default:
			writeError(w, http.StatusBadRequest, "validation", "Некорректный статус игрока")
			return
		}
	}
	if req.Gender != nil {
		g := strings.TrimSpace(*req.Gender)
		if g != "" && g != "male" && g != "female" {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный пол")
			return
		}
	}
	if req.AvatarURL != nil {
		u := strings.TrimSpace(*req.AvatarURL)
		if u != "" && !strings.HasPrefix(u, "/api/files/") {
			writeError(w, http.StatusBadRequest, "validation", "avatar_url должен указывать на загруженный файл")
			return
		}
	}
	var birthDate pgtype.Date
	if req.BirthDate != nil {
		bd := strings.TrimSpace(*req.BirthDate)
		if bd != "" {
			t, err := time.Parse("2006-01-02", bd)
			if err != nil {
				writeError(w, http.StatusBadRequest, "validation", "Дата рождения: YYYY-MM-DD")
				return
			}
			if msg := limits.ValidateAge(t, time.Now().UTC()); msg != "" {
				writeError(w, http.StatusBadRequest, "validation", msg)
				return
			}
			birthDate = pgtype.Date{Time: t, Valid: true}
		} else {
			birthDate = pgtype.Date{}
		}
	}

	if _, err := s.loadClubProfile(r, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Игрок не найден в этом клубе")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось обновить игрока")
		return
	}

	ctx := r.Context()
	before, err := s.store.Queries.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Игрок не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось обновить игрока")
		return
	}

	user := before
	if namePatch {
		user, err = s.store.Queries.UpdateUserNames(ctx, sqlc.UpdateUserNamesParams{
			ID:        id,
			FirstName: firstName,
			LastName:  lastName,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось обновить ФИО")
			return
		}
	}

	prof, err := s.store.Queries.UpdateProfilePublic(ctx, sqlc.UpdateProfilePublicParams{
		UserID:       id,
		Level:        optionalTextPtr(req.Level),
		Gender:       optionalTextPtr(req.Gender),
		City:         optionalTextPtr(req.City),
		Bio:          optionalTextPtr(req.Bio),
		AvatarUrl:    optionalTextPtr(req.AvatarURL),
		PlayerStatus: optionalTextPtr(req.PlayerStatus),
		BirthDate:    birthDate,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Игрок не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось обновить игрока")
		return
	}

	diff := map[string]any{
		"level":  prof.Level,
		"status": prof.PlayerStatus,
		"city":   prof.City,
	}
	if namePatch {
		diff["before"] = map[string]any{
			"first_name": before.FirstName,
			"last_name":  before.LastName,
		}
		diff["after"] = map[string]any{
			"first_name": user.FirstName,
			"last_name":  user.LastName,
		}
		diff["first_name"] = user.FirstName
		diff["last_name"] = user.LastName
	}
	s.insertAudit(r, "player.update", "user", uuidString(prof.UserID), diff)
	writeJSON(w, http.StatusOK, map[string]any{
		"player": map[string]any{
			"id":             uuidString(prof.UserID),
			"slug":           prof.Slug,
			"first_name":     user.FirstName,
			"last_name":      user.LastName,
			"level":          prof.Level,
			"status":         prof.PlayerStatus,
			"rating":         prof.Rating,
			"points":         prof.Points,
			"city":           prof.City,
			"bio":            prof.Bio,
			"matches_played": prof.MatchesPlayed,
		},
	})
}

func publicPlayerFromRow(row sqlc.ListPublicPlayersRow) playerJSON {
	return playerJSON{
		ID:            uuidString(row.ID),
		Slug:          row.Slug,
		FirstName:     row.FirstName,
		LastName:      row.LastName,
		Level:         row.Level,
		Category:      row.Level,
		Gender:        textPtr(row.Gender),
		City:          row.City,
		Bio:           row.Bio,
		FavoriteClub:  row.FavoriteClub,
		PlayingStyle:  row.PlayingStyle,
		AvatarURL:     textPtr(row.AvatarUrl),
		Status:        row.PlayerStatus,
		Rating:        round1(row.Rating),
		Points:        row.Points,
		SinglesPoints: row.SinglesPoints,
		DoublesPoints: row.DoublesPoints,
		MatchesPlayed: row.MatchesPlayed,
		Wins:          row.Wins,
		Losses:        row.Losses,
		Provisional:   row.MatchesPlayed < 10,
		MemberSince:   formatTS(row.CreatedAt),
	}
}

func publicPlayerDetail(row sqlc.GetPublicPlayerBySlugRow) playerJSON {
	return playerJSON{
		ID:            uuidString(row.ID),
		Slug:          row.Slug,
		FirstName:     row.FirstName,
		LastName:      row.LastName,
		Level:         row.Level,
		Category:      row.Level,
		Gender:        textPtr(row.Gender),
		City:          row.City,
		Bio:           row.Bio,
		FavoriteClub:  row.FavoriteClub,
		PlayingStyle:  row.PlayingStyle,
		AvatarURL:     textPtr(row.AvatarUrl),
		Status:        row.PlayerStatus,
		Rating:        round1(row.Rating),
		Points:        row.Points,
		SinglesPoints: row.SinglesPoints,
		DoublesPoints: row.DoublesPoints,
		MatchesPlayed: row.MatchesPlayed,
		Wins:          row.Wins,
		Losses:        row.Losses,
		Provisional:   row.MatchesPlayed < 10,
		MemberSince:   formatTS(row.CreatedAt),
	}
}

func organizerPlayerFromRow(row sqlc.ListOrganizerPlayersRow) playerJSON {
	var verifiedAt *string
	if ts := formatTS(row.VerifiedAt); ts != "" {
		verifiedAt = &ts
	}
	return playerJSON{
		ID:                 uuidString(row.ID),
		Slug:               row.Slug,
		FirstName:          row.FirstName,
		LastName:           row.LastName,
		Level:              row.Level,
		Category:           row.Level,
		Gender:             textPtr(row.Gender),
		City:               row.City,
		Bio:                row.Bio,
		FavoriteClub:       row.FavoriteClub,
		PlayingStyle:       row.PlayingStyle,
		AvatarURL:          textPtr(row.AvatarUrl),
		Status:             row.PlayerStatus,
		BirthDate:          formatDate(row.BirthDate),
		VerificationStatus: string(row.VerificationStatus),
		VerifiedAt:         verifiedAt,
		Rating:             round1(row.Rating),
		Points:             row.Points,
		SinglesPoints:      row.SinglesPoints,
		DoublesPoints:      row.DoublesPoints,
		MatchesPlayed:      row.MatchesPlayed,
		Wins:               row.Wins,
		Losses:             row.Losses,
		Provisional:        row.MatchesPlayed < 10,
		Email:              emailString(row.Email),
		Phone:              publicPhone(row.Phone),
		UserStatus:         string(row.UserStatus),
		Role:               string(row.Role),
		MemberSince:        formatTS(row.CreatedAt),
		IsPlaceholder:      !row.Email.Valid,
	}
}

func organizerPlayerFromAllRow(row sqlc.ListAllOrganizerPlayersRow) playerJSON {
	return organizerPlayerFromRow(sqlc.ListOrganizerPlayersRow(row))
}

func optionalText(s string) pgtype.Text {
	if strings.TrimSpace(s) == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

func optionalTextPtr(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: v, Valid: true}
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}

func queryInt(r *http.Request, key string, def, min, max int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}
