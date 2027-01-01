package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	identityConflictOpen      = "open"
	identityConflictLinked    = "linked"
	identityConflictDismissed = "dismissed"

	identityReasonFIOMismatch    = "fio_mismatch"
	identityReasonPhoneHint      = "phone_hint"
	identityReasonAmbiguousEmail = "ambiguous_email"
	identityReasonManual         = "manual"
)

type identityMergeConflictJSON struct {
	ID                string  `json:"id"`
	Status            string  `json:"status"`
	Reason            string  `json:"reason"`
	Email             *string `json:"email,omitempty"`
	Provider          string  `json:"provider"`
	ProviderUID       string  `json:"provider_uid"`
	ProposedFirstName string  `json:"proposed_first_name"`
	ProposedLastName  string  `json:"proposed_last_name"`
	ProposedPhone     *string `json:"proposed_phone,omitempty"`
	CandidateUserID   *string `json:"candidate_user_id,omitempty"`
	Note              string  `json:"note"`
	CreatedBy         *string `json:"created_by,omitempty"`
	ResolvedBy        *string `json:"resolved_by,omitempty"`
	ResolvedAt        *string `json:"resolved_at,omitempty"`
	ResolutionNote    string  `json:"resolution_note"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
}

func identityMergeConflictFromRow(row sqlc.IdentityMergeConflict) identityMergeConflictJSON {
	out := identityMergeConflictJSON{
		ID:                uuidString(row.ID),
		Status:            row.Status,
		Reason:            row.Reason,
		Provider:          row.Provider,
		ProviderUID:       row.ProviderUid,
		ProposedFirstName: row.ProposedFirstName,
		ProposedLastName:  row.ProposedLastName,
		Note:              row.Note,
		ResolutionNote:    row.ResolutionNote,
		CreatedAt:         row.CreatedAt.Time.UTC().Format(time.RFC3339),
		UpdatedAt:         row.UpdatedAt.Time.UTC().Format(time.RFC3339),
	}
	if row.Email.Valid {
		v := row.Email.String
		out.Email = &v
	}
	if row.ProposedPhone.Valid {
		v := row.ProposedPhone.String
		out.ProposedPhone = &v
	}
	if row.CandidateUserID.Valid {
		v := uuidString(row.CandidateUserID)
		out.CandidateUserID = &v
	}
	if row.CreatedBy.Valid {
		v := uuidString(row.CreatedBy)
		out.CreatedBy = &v
	}
	if row.ResolvedBy.Valid {
		v := uuidString(row.ResolvedBy)
		out.ResolvedBy = &v
	}
	if row.ResolvedAt.Valid {
		v := row.ResolvedAt.Time.UTC().Format(time.RFC3339)
		out.ResolvedAt = &v
	}
	return out
}

func normalizeIdentityConflictReason(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case identityReasonFIOMismatch, identityReasonPhoneHint, identityReasonAmbiguousEmail, identityReasonManual:
		return strings.ToLower(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

func actorUUID(r *http.Request) pgtype.UUID {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		return pgtype.UUID{}
	}
	return user.ID
}

// enqueueIdentityMergeConflict creates or returns an existing open conflict for provider_uid.
func (s *Server) enqueueIdentityMergeConflict(
	r *http.Request,
	reason, email, provider, providerUID, firstName, lastName, phone, note string,
	candidateUserID pgtype.UUID,
) (sqlc.IdentityMergeConflict, bool, error) {
	ctx := r.Context()
	if existing, err := s.store.Queries.GetOpenIdentityMergeConflictByProviderUID(ctx, sqlc.GetOpenIdentityMergeConflictByProviderUIDParams{
		Provider:    provider,
		ProviderUid: providerUID,
	}); err == nil {
		return existing, false, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.IdentityMergeConflict{}, false, err
	}

	created, err := s.store.Queries.CreateIdentityMergeConflict(ctx, sqlc.CreateIdentityMergeConflictParams{
		Reason:            reason,
		Email:             textEmail(email),
		Provider:          provider,
		ProviderUid:       providerUID,
		ProposedFirstName: strings.TrimSpace(firstName),
		ProposedLastName:  strings.TrimSpace(lastName),
		ProposedPhone:     optionalText(strings.TrimSpace(phone)),
		CandidateUserID:   candidateUserID,
		Note:              strings.TrimSpace(note),
		CreatedBy:         actorUUID(r),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			existing, getErr := s.store.Queries.GetOpenIdentityMergeConflictByProviderUID(ctx, sqlc.GetOpenIdentityMergeConflictByProviderUIDParams{
				Provider:    provider,
				ProviderUid: providerUID,
			})
			if getErr == nil {
				return existing, false, nil
			}
		}
		return sqlc.IdentityMergeConflict{}, false, err
	}
	return created, true, nil
}

// handleListIdentityMergeConflicts GET /api/organizer/identity/conflicts?status=open
func (s *Server) handleListIdentityMergeConflicts(w http.ResponseWriter, r *http.Request) {
	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	var statusArg pgtype.Text
	switch statusFilter {
	case "":
		// all
	case identityConflictOpen, identityConflictLinked, identityConflictDismissed:
		statusArg = optionalText(statusFilter)
	default:
		writeError(w, http.StatusBadRequest, "validation", "Некорректный status")
		return
	}

	limit := int32(100)
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			writeError(w, http.StatusBadRequest, "validation", "limit должен быть от 1 до 500")
			return
		}
		limit = int32(n)
	}

	rows, err := s.store.Queries.ListIdentityMergeConflicts(r.Context(), sqlc.ListIdentityMergeConflictsParams{
		Status:      statusArg,
		ResultLimit: limit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить очередь")
		return
	}
	out := make([]identityMergeConflictJSON, 0, len(rows))
	for _, row := range rows {
		item := identityMergeConflictFromRow(row)
		if s.switchHidden(r, "identity_conflict", item.ID) {
			continue
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": out})
}

// handleEnqueueIdentityMergeConflict POST /api/organizer/identity/conflicts
// Manual enqueue (or phone-hint → queue). Never creates a user_identity_links row.
func (s *Server) handleEnqueueIdentityMergeConflict(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason          string `json:"reason"`
		Provider        string `json:"provider"`
		ProviderUID     string `json:"provider_uid"`
		Email           string `json:"email"`
		FirstName       string `json:"first_name"`
		LastName        string `json:"last_name"`
		Phone           string `json:"phone"`
		CandidateUserID string `json:"candidate_user_id"`
		Note            string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	reason, ok := normalizeIdentityConflictReason(req.Reason)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Укажите reason: fio_mismatch, phone_hint, ambiguous_email или manual")
		return
	}
	provider, ok := normalizeIdentityProvider(req.Provider)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный provider")
		return
	}
	if provider != identityProviderFirebase {
		writeError(w, http.StatusBadRequest, "validation", "Пока поддерживается только provider=firebase")
		return
	}
	providerUID, ok := normalizeProviderUID(req.ProviderUID)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный provider_uid")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email != "" && !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный email")
		return
	}

	candidate := pgtype.UUID{}
	if id := strings.TrimSpace(req.CandidateUserID); id != "" {
		parsed, err := parseUUID(id)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный candidate_user_id")
			return
		}
		if _, err := s.store.Queries.GetUserByID(r.Context(), parsed); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "user_not_found", "Кандидат не найден")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить кандидата")
			return
		}
		candidate = parsed
	} else if email != "" {
		if user, err := s.store.Queries.GetUserByEmail(r.Context(), textEmail(email)); err == nil {
			candidate = user.ID
		} else if !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось найти пользователя")
			return
		}
	}

	conflict, created, err := s.enqueueIdentityMergeConflict(
		r, reason, email, provider, providerUID,
		req.FirstName, req.LastName, req.Phone, req.Note, candidate,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать конфликт")
		return
	}

	if created {
		s.insertAudit(r, "identity.conflict_enqueue", "identity_merge_conflict", uuidString(conflict.ID), map[string]any{
			"reason":       reason,
			"provider":     provider,
			"provider_uid": providerUID,
			"email":        email,
		})
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"conflict": identityMergeConflictFromRow(conflict),
		"created":  created,
	})
}

// handleResolveIdentityMergeConflict POST /api/organizer/identity/conflicts/{id}/resolve
// { "action": "link"|"dismiss", "user_id"?: "...", "note"?: "..." }
// Link uses email-first rules; phone is never used to choose the target.
func (s *Server) handleResolveIdentityMergeConflict(w http.ResponseWriter, r *http.Request) {
	conflictID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	var req struct {
		Action string `json:"action"`
		UserID string `json:"user_id"`
		Note   string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "link" && action != "dismiss" {
		writeError(w, http.StatusBadRequest, "validation", "action: link или dismiss")
		return
	}

	ctx := r.Context()
	conflict, err := s.store.Queries.GetIdentityMergeConflict(ctx, conflictID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Конфликт не найден")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить конфликт")
		return
	}
	if conflict.Status != identityConflictOpen {
		writeError(w, http.StatusConflict, "already_resolved", "Конфликт уже закрыт")
		return
	}

	if action == "dismiss" {
		resolved, err := s.store.Queries.ResolveIdentityMergeConflict(ctx, sqlc.ResolveIdentityMergeConflictParams{
			ID:              conflictID,
			Status:          identityConflictDismissed,
			ResolvedBy:      actorUUID(r),
			ResolutionNote:  strings.TrimSpace(req.Note),
			CandidateUserID: pgtype.UUID{},
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusConflict, "already_resolved", "Конфликт уже закрыт")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось закрыть конфликт")
			return
		}
		s.insertAudit(r, "identity.conflict_dismiss", "identity_merge_conflict", uuidString(resolved.ID), map[string]any{
			"provider":     resolved.Provider,
			"provider_uid": resolved.ProviderUid,
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"conflict": identityMergeConflictFromRow(resolved),
			"action":   "dismiss",
		})
		return
	}

	// action == link
	var targetUser sqlc.User
	if uid := strings.TrimSpace(req.UserID); uid != "" {
		parsed, err := parseUUID(uid)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный user_id")
			return
		}
		targetUser, err = s.store.Queries.GetUserByID(ctx, parsed)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "user_not_found", "Пользователь не найден")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось найти пользователя")
			return
		}
	} else if conflict.CandidateUserID.Valid {
		targetUser, err = s.store.Queries.GetUserByID(ctx, conflict.CandidateUserID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "user_not_found", "Кандидат больше не существует — укажите user_id")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось найти пользователя")
			return
		}
	} else if conflict.Email.Valid && strings.TrimSpace(conflict.Email.String) != "" {
		targetUser, err = s.store.Queries.GetUserByEmail(ctx, textEmail(conflict.Email.String))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "user_not_found", "Нет пользователя с email конфликта — укажите user_id")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось найти пользователя")
			return
		}
	} else {
		writeError(w, http.StatusBadRequest, "validation", "Укажите user_id для связи")
		return
	}

	emailAtLink := ""
	if targetUser.Email.Valid {
		emailAtLink = strings.ToLower(strings.TrimSpace(targetUser.Email.String))
	}
	if emailAtLink == "" && conflict.Email.Valid {
		emailAtLink = strings.ToLower(strings.TrimSpace(conflict.Email.String))
	}

	link, created, err := s.createIdentityLinkForUser(ctx, targetUser.ID, conflict.Provider, conflict.ProviderUid, emailAtLink)
	if err != nil {
		writeIdentityLinkError(w, err)
		return
	}

	resolved, err := s.store.Queries.ResolveIdentityMergeConflict(ctx, sqlc.ResolveIdentityMergeConflictParams{
		ID:              conflictID,
		Status:          identityConflictLinked,
		ResolvedBy:      actorUUID(r),
		ResolutionNote:  strings.TrimSpace(req.Note),
		CandidateUserID: targetUser.ID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "already_resolved", "Конфликт уже закрыт")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Связь создана, но конфликт не закрыт")
		return
	}

	s.insertAudit(r, "identity.conflict_link", "identity_merge_conflict", uuidString(resolved.ID), map[string]any{
		"provider":     resolved.Provider,
		"provider_uid": resolved.ProviderUid,
		"user_id":      uuidString(targetUser.ID),
		"link_created": created,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"conflict": identityMergeConflictFromRow(resolved),
		"link":     identityLinkFromRow(link),
		"created":  created,
		"action":   "link",
	})
}

// handleOrganizerIdentityPhoneHint POST /api/organizer/identity/phone-hint
// Returns club players with matching last-10 phone digits. Never creates a link.
func (s *Server) handleOrganizerIdentityPhoneHint(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Phone string `json:"phone"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	phoneKey := phoneDigitsForMatch(req.Phone)
	if phoneKey == "" {
		writeError(w, http.StatusBadRequest, "validation", "Укажите надёжный телефон (подсказка, не автосвязь)")
		return
	}

	rows, err := s.store.Queries.FindClubPlayersByPhoneDigits(r.Context(), sqlc.FindClubPlayersByPhoneDigitsParams{
		ClubID:      s.currentClubID(r),
		PhoneDigits: optionalText(phoneKey),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось найти подсказки")
		return
	}

	candidates := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		candidates = append(candidates, map[string]any{
			"id":             uuidString(row.ID),
			"email":          emailString(row.Email),
			"first_name":     row.FirstName,
			"last_name":      row.LastName,
			"slug":           row.Slug,
			"level":          row.Level,
			"phone":          publicPhone(row.Phone),
			"user_status":    string(row.UserStatus),
			"is_placeholder": !row.Email.Valid || strings.TrimSpace(row.Email.String) == "",
			"match_by":       "phone",
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"phone_key":  phoneKey,
		"hint_only":  true,
		"autolink":   false,
		"candidates": candidates,
	})
}
