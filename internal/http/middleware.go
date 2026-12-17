package httpapi

import (
	"errors"
	"net/http"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
)

func (s *Server) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(s.cfg.SessionCookieName())
		if err == nil && cookie.Value != "" && s.store != nil {
			user, loadErr := auth.LoadSessionUser(r.Context(), s.store, cookie.Value)
			if loadErr == nil && user != nil {
				r = r.WithContext(auth.SetUser(r.Context(), user))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.UserFromContext(r.Context()) == nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireOrganizer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.requireClubOrganizerRole(r); err != nil {
			if errors.Is(err, errUnauthorized) {
				writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
				return
			}
			if errors.Is(err, errForbiddenClub) {
				writeError(w, http.StatusForbidden, "forbidden", "Нужна роль организатора турниров или владельца клуба")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireClubContent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.requireClubContentRole(r); s.writeClubContentRoleError(w, err) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requirePeopleAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.requirePeopleAdminRole(r); s.writeAdminRoleError(w, err) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireClubOwner(next http.Handler) http.Handler {
	return s.requirePeopleAdmin(next)
}

func (s *Server) requireSuperadmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := s.requireSuperadminRole(r); s.writeSuperRoleError(w, err) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireApproved(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := auth.UserFromContext(r.Context())
		if user == nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
			return
		}
		if user.Status != sqlc.UserStatusApproved {
			writeError(w, http.StatusForbidden, "forbidden", "Заявка доступна только подтверждённым игрокам")
			return
		}
		next.ServeHTTP(w, r)
	})
}
