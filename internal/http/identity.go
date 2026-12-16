package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/crypto"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	identityProviderFirebase = "firebase"
	pairlyLoginRateLimitKey  = "pairly-login:"
)

var identityProviderRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

type identityLinkRequest struct {
	Provider    string `json:"provider"`
	ProviderUID string `json:"provider_uid"`
	Email       string `json:"email"`
}

type pairlyLoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type identityLinkJSON struct {
	ID          string  `json:"id"`
	UserID      string  `json:"user_id"`
	Provider    string  `json:"provider"`
	ProviderUID string  `json:"provider_uid"`
	EmailAtLink *string `json:"email_at_link,omitempty"`
	LinkedAt    string  `json:"linked_at"`
}

func identityLinkFromRow(row sqlc.UserIdentityLink) identityLinkJSON {
	out := identityLinkJSON{
		ID:          uuidString(row.ID),
		UserID:      uuidString(row.UserID),
		Provider:    row.Provider,
		ProviderUID: row.ProviderUid,
		LinkedAt:    row.LinkedAt.Time.UTC().Format(time.RFC3339),
	}
	if row.EmailAtLink.Valid {
		v := row.EmailAtLink.String
		out.EmailAtLink = &v
	}
	return out
}

func normalizeIdentityProvider(raw string) (string, bool) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if !identityProviderRe.MatchString(p) {
		return "", false
	}
	return p, true
}

func normalizeProviderUID(raw string) (string, bool) {
	uid := strings.TrimSpace(raw)
	if uid == "" || len(uid) > 128 {
		return "", false
	}
	return uid, true
}

// handlePairlyLogin authenticates against Postgres and issues a session for
// approved OR pending users (MP-182 IdP=A). Rejected stays blocked.
// Tournament write routes still require approved + verification via middleware.
func (s *Server) handlePairlyLogin(w http.ResponseWriter, r *http.Request) {
	var req pairlyLoginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "validation", "Заполните email и пароль")
		return
	}

	ip := remoteIPString(r)
	limitKey := pairlyLoginRateLimitKey + ip + ":" + email
	if !s.limiter.Allowed(limitKey) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много попыток. Подождите несколько минут.")
		return
	}

	ctx := r.Context()
	user, err := s.store.Queries.GetUserByEmail(ctx, textEmail(email))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			_ = s.limiter.Record(limitKey)
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "Неверный email или пароль")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось выполнить вход")
		return
	}

	ok, err := crypto.VerifyPassword(req.Password, user.PasswordHash)
	if err != nil || !ok {
		_ = s.limiter.Record(limitKey)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Неверный email или пароль")
		return
	}

	name := user.FirstName + " " + user.LastName
	switch user.Status {
	case sqlc.UserStatusRejected:
		writeJSON(w, http.StatusForbidden, errorBody{
			Code:    "rejected",
			Message: "Заявка " + name + " отклонена. Свяжитесь с организатором.",
		})
		return
	case sqlc.UserStatusPending, sqlc.UserStatusApproved:
		// pending may use pairly.space (matches); tournaments stay gated.
	default:
		writeError(w, http.StatusForbidden, "forbidden", "Вход недоступен")
		return
	}

	profile, err := s.store.Queries.GetProfileByUserID(ctx, user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось выполнить вход")
		return
	}

	token, _, err := auth.CreateSessionToken(ctx, s.store, user.ID, r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось выполнить вход")
		return
	}
	s.limiter.Reset(limitKey)
	s.setSessionCookie(w, token)

	links, _ := s.store.Queries.ListIdentityLinksByUser(ctx, user.ID)
	linkJSON := make([]identityLinkJSON, 0, len(links))
	for _, row := range links {
		linkJSON = append(linkJSON, identityLinkFromRow(row))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user":           userWithProfileJSON(user, profile.Level, profile.Phone, user.CreatedAt, user.UpdatedAt),
		"identity_links": linkJSON,
		"pairly_login":   true,
	})
}

// handleListMyIdentityLinks GET /api/auth/me/identity-links
func (s *Server) handleListMyIdentityLinks(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	rows, err := s.store.Queries.ListIdentityLinksByUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить связи")
		return
	}
	out := make([]identityLinkJSON, 0, len(rows))
	for _, row := range rows {
		out = append(out, identityLinkFromRow(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": out})
}

// handleLinkMyIdentity POST /api/auth/me/identity-links
// Email-first: provider email must match the session user's email.
func (s *Server) handleLinkMyIdentity(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}

	var req identityLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	provider, ok := normalizeIdentityProvider(req.Provider)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный provider")
		return
	}
	providerUID, ok := normalizeProviderUID(req.ProviderUID)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный provider_uid")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "validation", "Укажите email для связи")
		return
	}

	sessionEmail := strings.ToLower(strings.TrimSpace(user.Email))
	if sessionEmail == "" || sessionEmail != email {
		writeError(w, http.StatusConflict, "email_mismatch", "Email провайдера должен совпадать с email аккаунта")
		return
	}

	ctx := r.Context()

	// Idempotent: same user + provider + uid already linked.
	if existing, err := s.store.Queries.GetIdentityLinkByProviderUID(ctx, sqlc.GetIdentityLinkByProviderUIDParams{
		Provider:    provider,
		ProviderUid: providerUID,
	}); err == nil {
		if existing.UserID != user.ID {
			writeError(w, http.StatusConflict, "provider_uid_taken", "Этот внешний аккаунт уже связан с другим пользователем")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"link": identityLinkFromRow(existing), "created": false})
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить связь")
		return
	}

	if _, err := s.store.Queries.GetIdentityLinkByUserProvider(ctx, sqlc.GetIdentityLinkByUserProviderParams{
		UserID:   user.ID,
		Provider: provider,
	}); err == nil {
		writeError(w, http.StatusConflict, "provider_already_linked", "У аккаунта уже есть связь с этим провайдером")
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить связь")
		return
	}

	link, err := s.store.Queries.CreateIdentityLink(ctx, sqlc.CreateIdentityLinkParams{
		UserID:      user.ID,
		Provider:    provider,
		ProviderUid: providerUID,
		EmailAtLink: textEmail(email),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "link_conflict", "Связь уже существует")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать связь")
		return
	}

	s.insertAudit(r, "identity.link", "user", uuidString(user.ID), map[string]any{
		"provider":     provider,
		"provider_uid": providerUID,
		"email":        email,
	})

	writeJSON(w, http.StatusCreated, map[string]any{"link": identityLinkFromRow(link), "created": true})
}

// handleResolveIdentityByEmail GET-style lookup for organizers: links + user by email.
// POST /api/organizer/identity/by-email { "email": "..." }
func (s *Server) handleOrganizerIdentityByEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "validation", "Укажите email")
		return
	}

	ctx := r.Context()
	user, err := s.store.Queries.GetUserByEmail(ctx, textEmail(email))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusOK, map[string]any{
				"email":  email,
				"user":   nil,
				"links":  []identityLinkJSON{},
				"status": "postgres_missing",
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось найти пользователя")
		return
	}

	links, err := s.store.Queries.ListIdentityLinksByUser(ctx, user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить связи")
		return
	}
	linkJSON := make([]identityLinkJSON, 0, len(links))
	for _, row := range links {
		linkJSON = append(linkJSON, identityLinkFromRow(row))
	}

	level, phone := "", pgtype.Text{}
	if profile, err := s.store.Queries.GetProfileByUserID(ctx, user.ID); err == nil {
		level = profile.Level
		phone = profile.Phone
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"email":  email,
		"user":   userWithProfileJSON(user, level, phone, user.CreatedAt, user.UpdatedAt),
		"links":  linkJSON,
		"status": "email_match",
	})
}

// handleOrganizerLinkIdentity email-first merge: attach provider_uid to user found by email.
// POST /api/organizer/identity/link { provider, provider_uid, email }
func (s *Server) handleOrganizerLinkIdentity(w http.ResponseWriter, r *http.Request) {
	var req identityLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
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
	if email == "" || !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "validation", "Укажите email")
		return
	}

	ctx := r.Context()
	user, err := s.store.Queries.GetUserByEmail(ctx, textEmail(email))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "user_not_found", "Пользователь с таким email не найден в Postgres")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось найти пользователя")
		return
	}

	if existing, err := s.store.Queries.GetIdentityLinkByProviderUID(ctx, sqlc.GetIdentityLinkByProviderUIDParams{
		Provider:    provider,
		ProviderUid: providerUID,
	}); err == nil {
		if existing.UserID != user.ID {
			writeError(w, http.StatusConflict, "provider_uid_taken", "Внешний UID уже связан с другим аккаунтом")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"link": identityLinkFromRow(existing), "created": false})
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить связь")
		return
	}

	if other, err := s.store.Queries.GetIdentityLinkByUserProvider(ctx, sqlc.GetIdentityLinkByUserProviderParams{
		UserID:   user.ID,
		Provider: provider,
	}); err == nil {
		writeError(w, http.StatusConflict, "provider_already_linked", "У пользователя уже есть связь "+other.ProviderUid)
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить связь")
		return
	}

	link, err := s.store.Queries.CreateIdentityLink(ctx, sqlc.CreateIdentityLinkParams{
		UserID:      user.ID,
		Provider:    provider,
		ProviderUid: providerUID,
		EmailAtLink: textEmail(email),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "link_conflict", "Связь уже существует")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось создать связь")
		return
	}

	s.insertAudit(r, "identity.link_organizer", "user", uuidString(user.ID), map[string]any{
		"provider":     provider,
		"provider_uid": providerUID,
		"email":        email,
	})

	writeJSON(w, http.StatusCreated, map[string]any{"link": identityLinkFromRow(link), "created": true})
}
