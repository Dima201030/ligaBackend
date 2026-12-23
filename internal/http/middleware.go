package httpapi

import (
	"errors"
	"net/http"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/capabilities"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
)

func (s *Server) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token := s.readSessionCookie(r); token != "" && s.store != nil {
			user, loadErr := auth.LoadSessionUser(r.Context(), s.store, token)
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
		if s.actorIsCapabilityEditor(r) {
			next.ServeHTTP(w, r)
			return
		}
		ready, readyErr := s.actorUsesCapabilityModel(r)
		if readyErr != nil {
			writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
			return
		}
		if ready {
			ok, err := s.actorHasAnyCap(r)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
				return
			}
			inClub, clubErr := s.actorCanAccessClub(r)
			if clubErr != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
				return
			}
			if !ok || !inClub {
				writeError(w, http.StatusForbidden, "forbidden", "Недостаточно прав")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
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
	return s.requireCapability(capabilities.Wipe)(next)
}

func (s *Server) requireCapability(cap string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ready, err := s.actorUsesCapabilityModel(r)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
				return
			}
			if s.actorIsCapabilityEditor(r) && cap == capabilities.Players && r.Method == http.MethodGet {
				next.ServeHTTP(w, r)
				return
			}
			if !ready {
				// Legacy role matrix until the account is migrated onto toggles.
				switch cap {
				case capabilities.Analytics, capabilities.Wipe, capabilities.Secrets:
					if err := s.requireLegacySuperadmin(r); s.writeSuperRoleError(w, err) {
						return
					}
				case capabilities.ClubMembers, capabilities.Applications, capabilities.CreateClub:
					if _, err := s.requirePeopleAdminRole(r); s.writeAdminRoleError(w, err) {
						return
					}
				case capabilities.ClubSettings, capabilities.ClubContent, capabilities.Audit:
					if _, err := s.requireClubContentRole(r); s.writeClubContentRoleError(w, err) {
						return
					}
				default:
					if _, err := s.requireClubOrganizerRole(r); err != nil {
						if errors.Is(err, errUnauthorized) {
							writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
							return
						}
						writeError(w, http.StatusForbidden, "forbidden", "Недостаточно прав")
						return
					}
				}
				next.ServeHTTP(w, r)
				return
			}
			if err := s.requireReadyCap(r, cap); err != nil {
				if errors.Is(err, errUnauthorized) {
					writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
					return
				}
				writeError(w, http.StatusForbidden, "forbidden", "Недостаточно прав")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) requireLegacySuperadmin(r *http.Request) error {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return errUnauthorized
	}
	if actor.Role != sqlc.UserRoleSuperadmin {
		return errForbiddenSuper
	}
	return nil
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
