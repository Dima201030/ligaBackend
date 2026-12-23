package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/capabilities"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type capSnapshot struct {
	ready bool
	caps  []string
}

type capContextKey string

const actorCapsKey capContextKey = "actor_caps"

func (s *Server) capabilityEditorEmail() string {
	email := strings.ToLower(strings.TrimSpace(s.cfg.CapabilityEditorEmail))
	if email == "" {
		return "dima@kojem.ru"
	}
	return email
}

func (s *Server) actorIsCapabilityEditor(r *http.Request) bool {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return false
	}
	return strings.ToLower(strings.TrimSpace(actor.Email)) == s.capabilityEditorEmail()
}

func (s *Server) loadActorCaps(r *http.Request) (capSnapshot, error) {
	if cached, ok := r.Context().Value(actorCapsKey).(capSnapshot); ok {
		return cached, nil
	}
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return capSnapshot{}, errUnauthorized
	}
	return s.loadUserCaps(r.Context(), actor.ID, actor.Role)
}

func (s *Server) loadUserCaps(ctx context.Context, userID pgtype.UUID, role sqlc.UserRole) (capSnapshot, error) {
	if s.store == nil {
		return capSnapshot{}, nil
	}
	row, err := s.store.Queries.GetUserCapabilities(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return capSnapshot{}, nil
		}
		return capSnapshot{}, err
	}
	if row.CapabilitiesReady {
		return capSnapshot{ready: true, caps: capabilities.Normalize(row.Capabilities)}, nil
	}
	memberships, err := s.store.Queries.ListUserClubMemberships(ctx, userID)
	if err != nil {
		return capSnapshot{}, err
	}
	return capSnapshot{ready: false, caps: capabilities.FromLegacy(role, memberships)}, nil
}

func (s *Server) actorHasCap(r *http.Request, cap string) (bool, error) {
	snap, err := s.loadActorCaps(r)
	if err != nil {
		return false, err
	}
	if !snap.ready {
		return false, nil
	}
	return capabilities.Has(snap.caps, cap), nil
}

func (s *Server) actorHasAnyCap(r *http.Request) (bool, error) {
	snap, err := s.loadActorCaps(r)
	if err != nil {
		return false, err
	}
	if !snap.ready {
		return false, nil
	}
	return capabilities.HasAny(snap.caps), nil
}

func (s *Server) userHasAnyCap(ctx context.Context, user sqlc.User) (bool, error) {
	snap, err := s.loadUserCaps(ctx, user.ID, user.Role)
	if err != nil {
		return false, err
	}
	if snap.ready {
		return capabilities.HasAny(snap.caps), nil
	}
	return auth.IsOrganizerOrAbove(user.Role), nil
}

func (s *Server) actorUsesCapabilityModel(r *http.Request) (bool, error) {
	snap, err := s.loadActorCaps(r)
	if err != nil {
		return false, err
	}
	return snap.ready, nil
}

func (s *Server) actorCanAccessClub(r *http.Request) (bool, error) {
	snap, err := s.loadActorCaps(r)
	if err != nil {
		return false, err
	}
	if capabilities.Has(snap.caps, capabilities.AnyClub) {
		return true, nil
	}
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return false, errUnauthorized
	}
	mem, err := s.loadClubMembership(r, actor.ID)
	if err != nil {
		return false, err
	}
	if !snap.ready {
		if mem.found && mem.status == sqlc.ClubMemberStatusActive && clubRoleRank(mem.role) >= clubRoleRank(sqlc.ClubMemberRoleOrganizer) {
			return true, nil
		}
		return auth.IsOrganizerOrAbove(actor.Role), nil
	}
	return mem.found && mem.status == sqlc.ClubMemberStatusActive, nil
}

func (s *Server) actorCanAccessClubID(r *http.Request, clubID pgtype.UUID) (bool, error) {
	snap, err := s.loadActorCaps(r)
	if err != nil {
		return false, err
	}
	if capabilities.Has(snap.caps, capabilities.AnyClub) {
		return true, nil
	}
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return false, errUnauthorized
	}
	row, err := s.store.Queries.GetClubMembership(r.Context(), sqlc.GetClubMembershipParams{
		ClubID: clubID,
		UserID: actor.ID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if !snap.ready {
				return auth.IsOrganizerOrAbove(actor.Role), nil
			}
			return false, nil
		}
		return false, err
	}
	if row.Status != sqlc.ClubMemberStatusActive {
		if !snap.ready {
			return auth.IsOrganizerOrAbove(actor.Role), nil
		}
		return false, nil
	}
	if !snap.ready {
		return clubRoleRank(row.Role) >= clubRoleRank(sqlc.ClubMemberRoleOrganizer) || auth.IsOrganizerOrAbove(actor.Role), nil
	}
	return true, nil
}

func (s *Server) requireReadyCap(r *http.Request, cap string) error {
	ok, err := s.actorHasCap(r, cap)
	if err != nil {
		return err
	}
	if !ok {
		return errForbiddenClub
	}
	inClub, err := s.actorCanAccessClub(r)
	if err != nil {
		return err
	}
	if !inClub {
		return errForbiddenClub
	}
	return nil
}

func (s *Server) requestIsOrganizer(r *http.Request) bool {
	if s.store == nil {
		return false
	}
	user := auth.UserFromContext(r.Context())
	if user == nil {
		return false
	}
	ready, err := s.actorUsesCapabilityModel(r)
	if err != nil {
		return false
	}
	if !ready {
		if auth.IsOrganizerOrAbove(user.Role) {
			return true
		}
		ok, err := s.actorCanAccessClub(r)
		return err == nil && ok
	}
	ok, err := s.actorHasAnyCap(r)
	if err != nil || !ok {
		return false
	}
	inClub, err := s.actorCanAccessClub(r)
	return err == nil && inClub
}
