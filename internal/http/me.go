package httpapi

import (
	"net/http"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/capabilities"
	"github.com/Dima201030/ligaBackend/internal/uuidx"
)

type meProfileJSON struct {
	Slug               string  `json:"slug"`
	City               string  `json:"city"`
	Bio                string  `json:"bio"`
	FavoriteClub       string  `json:"favorite_club"`
	PlayingStyle       string  `json:"playing_style"`
	AvatarURL          *string `json:"avatar_url,omitempty"`
	Status             string  `json:"status"`
	BirthDate          *string `json:"birth_date,omitempty"`
	VerificationStatus string  `json:"verification_status"`
	VerifiedAt         *string `json:"verified_at,omitempty"`
	Rating             float64 `json:"rating"`
	Points             int32   `json:"points"`
	SinglesPoints      int32   `json:"singles_points"`
	DoublesPoints      int32   `json:"doubles_points"`
	MatchesPlayed      int32   `json:"matches_played"`
	Wins               int32   `json:"wins"`
	Losses             int32   `json:"losses"`
	MemberSince        string  `json:"member_since,omitempty"`
}

type meRegistrationJSON struct {
	ID                 string           `json:"id"`
	TournamentID       string           `json:"tournament_id"`
	TournamentSlug     string           `json:"tournament_slug"`
	TournamentTitle    string           `json:"tournament_title"`
	TournamentStartsAt string           `json:"tournament_starts_at"`
	TournamentEntryFee int32            `json:"tournament_entry_fee"`
	TournamentStatus   string           `json:"tournament_status"`
	Status             string           `json:"status"`
	LookingForPartner  bool             `json:"looking_for_partner"`
	PartnerID          *string          `json:"partner_id,omitempty"`
	PartnerName        *string          `json:"partner_name,omitempty"`
	Partner            *playerBriefJSON `json:"partner,omitempty"`
	Seed               *int32           `json:"seed,omitempty"`
	RegisteredAt       string           `json:"registered_at"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	out := map[string]any{"user": sessionUserJSON(user)}
	prof, err := s.store.Queries.GetProfileByUserID(r.Context(), user.ID)
	if err == nil {
		out["profile"] = meProfileFromRow(prof)
		out["notifications"] = decodeNotificationPrefs(prof.NotificationPrefs)
	}
	access, clubRole, accessErr := s.actorOrganizerAccess(r)
	if accessErr != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права клуба")
		return
	}
	out["organizer_access"] = access
	if clubRole != "" {
		out["club_role"] = string(clubRole)
	}
	snap, capErr := s.loadUserCaps(r.Context(), user.ID, user.Role)
	if capErr != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
		return
	}
	caps := snap.caps
	if caps == nil {
		caps = []string{}
	}
	out["capabilities"] = caps
	out["can_edit_capabilities"] = s.actorIsCapabilityEditor(r)
	out["disabled_tabs"] = s.disabledTabs(r)
	if s.actorIsCapabilityEditor(r) && access == organizerAccessNone && capabilities.HasAny(caps) {
		out["organizer_access"] = capabilities.AccessLabel(caps)
	}
	if s.actorIsCapabilityEditor(r) && access == organizerAccessNone {
		out["organizer_access"] = organizerAccessSuper
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMyRegistrations(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	rows, err := s.store.Queries.ListRegistrationsByPlayer(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить заявки")
		return
	}
	out := make([]meRegistrationJSON, 0, len(rows))
	for _, row := range rows {
		if s.switchHidden(r, "tournament", uuidString(row.TournamentID)) || s.switchHidden(r, "registration", uuidString(row.ID)) {
			continue
		}
		item := meRegistrationJSON{
			ID:                 uuidString(row.ID),
			TournamentID:       uuidString(row.TournamentID),
			TournamentSlug:     row.TournamentSlug,
			TournamentTitle:    row.TournamentTitle,
			TournamentStartsAt: formatTS(row.TournamentStartsAt),
			TournamentEntryFee: row.TournamentEntryFee,
			TournamentStatus:   string(row.TournamentStatus),
			Status:             string(row.Status),
			LookingForPartner:  row.LookingForPartner,
			RegisteredAt:       formatTS(row.CreatedAt),
		}
		if uuidx.Equal(row.PlayerID, user.ID) {
			if row.PartnerID.Valid {
				v := uuidString(row.PartnerID)
				item.PartnerID = &v
			}
		} else {
			v := uuidString(row.PlayerID)
			item.PartnerID = &v
		}
		if name := strings.TrimSpace(row.PartnerFirstName + " " + row.PartnerLastName); name != "" {
			item.PartnerName = &name
		}
		if item.PartnerID != nil && strings.TrimSpace(row.PartnerFirstName) != "" && strings.TrimSpace(row.PartnerLastName) != "" {
			item.Partner = &playerBriefJSON{
				ID:        *item.PartnerID,
				Slug:      strings.TrimSpace(row.PartnerSlug),
				FirstName: strings.TrimSpace(row.PartnerFirstName),
				LastName:  strings.TrimSpace(row.PartnerLastName),
				Level:     strings.TrimSpace(row.PartnerLevel),
			}
		}
		if row.Seed.Valid {
			v := row.Seed.Int32
			item.Seed = &v
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"registrations": out})
}

func (s *Server) handleMyMatches(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	ids, err := s.store.Queries.ListMatchIDsByPlayer(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить матчи")
		return
	}
	matches, err := s.loadMatchesByIDs(r, ids)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить матчи")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}
