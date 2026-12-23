package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/capabilities"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Organizer access scopes for the current club tenant (/me + UI gating).
//
// Matrix (Lil 2026-12-17):
//  1. club organizer  = club_memberships.role=organizer → "club"
//     tournaments/matches/bracket only in own club; club content/settings
//  2. platform organizer = users.role=organizer → "tournament"
//     tournaments in any club; no club content by default
//  3. admin = users.role=owner → "admin"
//     + people management; may assign club-org / platform-org / admin;
//     NOT superadmin; NOT analytics/wipe/secrets
//  4. superadmin = users.role=superadmin → "super"
//     analytics, wipe, secrets, assign superadmin
//
// club_memberships.role=owner (legacy club owner) → club-scoped "admin"
// for that club (people + content), without global users.role=owner powers.
const (
	organizerAccessNone       = "none"
	organizerAccessTournament = "tournament"
	organizerAccessClub       = "club"
	organizerAccessAdmin      = "admin"
	organizerAccessSuper      = "super"
	// Deprecated alias kept for older clients during rollout.
	organizerAccessFull = "full"
)

var (
	errForbiddenOwner       = errors.New("forbidden owner")
	errForbiddenAdmin       = errors.New("forbidden admin")
	errForbiddenClubContent = errors.New("forbidden club content")
	errForbiddenSuper       = errors.New("forbidden superadmin")
)

type membershipSnapshot struct {
	found  bool
	role   sqlc.ClubMemberRole
	status sqlc.ClubMemberStatus
}

func (s *Server) loadClubMembership(r *http.Request, userID pgtype.UUID) (membershipSnapshot, error) {
	row, err := s.store.Queries.GetClubMembership(r.Context(), sqlc.GetClubMembershipParams{
		ClubID: s.currentClubID(r),
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return membershipSnapshot{}, nil
		}
		return membershipSnapshot{}, err
	}
	return membershipSnapshot{found: true, role: row.Role, status: row.Status}, nil
}

// actorClubMembershipRole returns the effective club role for tournament gates.
// Active organizer/owner membership wins. Weaker membership (player) does not
// block platform organizer/admin/superadmin. Without membership, global role
// synthesizes organizer (platform org) or owner (admin/super).
func (s *Server) actorClubMembershipRole(r *http.Request) (sqlc.ClubMemberRole, error) {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return "", errUnauthorized
	}
	if ready, err := s.actorUsesCapabilityModel(r); err != nil {
		return "", err
	} else if ready {
		ok, err := s.actorHasAnyCap(r)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", errForbiddenClub
		}
		inClub, err := s.actorCanAccessClub(r)
		if err != nil {
			return "", err
		}
		if !inClub {
			return "", errForbiddenClub
		}
		return sqlc.ClubMemberRoleOrganizer, nil
	}
	mem, err := s.loadClubMembership(r, actor.ID)
	if err != nil {
		return "", err
	}
	if mem.found && mem.status == sqlc.ClubMemberStatusActive {
		if clubRoleRank(mem.role) >= clubRoleRank(sqlc.ClubMemberRoleOrganizer) {
			return mem.role, nil
		}
	}
	switch actor.Role {
	case sqlc.UserRoleSuperadmin, sqlc.UserRoleOwner:
		return sqlc.ClubMemberRoleOwner, nil
	case sqlc.UserRoleOrganizer:
		return sqlc.ClubMemberRoleOrganizer, nil
	default:
		return "", errForbiddenClub
	}
}

// userOwnsAnyClub reports whether the user has an active owner membership somewhere.
func (s *Server) userOwnsAnyClub(ctx context.Context, userID pgtype.UUID) (bool, error) {
	rows, err := s.store.Queries.ListUserClubMemberships(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.Role == sqlc.ClubMemberRoleOwner && row.Status == sqlc.ClubMemberStatusActive {
			return true, nil
		}
	}
	return false, nil
}

// canPublishTournamentToClub: platform organizer/admin/super anywhere;
// club organizer/owner membership only for that club.
func (s *Server) canPublishTournamentToClub(r *http.Request, clubID pgtype.UUID) (bool, error) {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return false, errUnauthorized
	}
	if ready, err := s.actorUsesCapabilityModel(r); err != nil {
		return false, err
	} else if ready {
		ok, err := s.actorHasCap(r, capabilities.Tournaments)
		if err != nil || !ok {
			return false, err
		}
		return s.actorCanAccessClubID(r, clubID)
	}
	if auth.IsOrganizerOrAbove(actor.Role) {
		return true, nil
	}
	row, err := s.store.Queries.GetClubMembership(r.Context(), sqlc.GetClubMembershipParams{
		ClubID: clubID,
		UserID: actor.ID,
	})
	if err == nil && row.Status == sqlc.ClubMemberStatusActive {
		return clubRoleRank(row.Role) >= clubRoleRank(sqlc.ClubMemberRoleOrganizer), nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	return false, nil
}

// actorOrganizerAccess resolves cabinet scope for /me and UI gating.
func (s *Server) actorOrganizerAccess(r *http.Request) (access string, role sqlc.ClubMemberRole, err error) {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return organizerAccessNone, "", nil
	}
	if ready, err := s.actorUsesCapabilityModel(r); err != nil {
		return organizerAccessNone, "", err
	} else if ready {
		snap, err := s.loadActorCaps(r)
		if err != nil {
			return organizerAccessNone, "", err
		}
		inClub, err := s.actorCanAccessClub(r)
		if err != nil {
			return organizerAccessNone, "", err
		}
		access := capabilities.AccessLabel(snap.caps)
		if access != organizerAccessNone && !inClub && !capabilities.Has(snap.caps, capabilities.AnyClub) {
			access = organizerAccessNone
		}
		mem, memErr := s.loadClubMembership(r, actor.ID)
		if memErr != nil {
			return organizerAccessNone, "", memErr
		}
		clubRole := sqlc.ClubMemberRole("")
		if mem.found && mem.status == sqlc.ClubMemberStatusActive {
			clubRole = mem.role
		}
		return access, clubRole, nil
	}
	mem, err := s.loadClubMembership(r, actor.ID)
	if err != nil {
		return organizerAccessNone, "", err
	}
	clubRole := sqlc.ClubMemberRole("")
	if mem.found && mem.status == sqlc.ClubMemberStatusActive {
		clubRole = mem.role
	}

	switch actor.Role {
	case sqlc.UserRoleSuperadmin:
		if clubRole == "" {
			clubRole = sqlc.ClubMemberRoleOwner
		}
		return organizerAccessSuper, clubRole, nil
	case sqlc.UserRoleOwner:
		if clubRole == "" {
			clubRole = sqlc.ClubMemberRoleOwner
		}
		return organizerAccessAdmin, clubRole, nil
	}

	if mem.found && mem.status == sqlc.ClubMemberStatusActive {
		switch mem.role {
		case sqlc.ClubMemberRoleOwner:
			return organizerAccessAdmin, mem.role, nil
		case sqlc.ClubMemberRoleOrganizer:
			return organizerAccessClub, mem.role, nil
		}
	}

	if actor.Role == sqlc.UserRoleOrganizer {
		return organizerAccessTournament, sqlc.ClubMemberRoleOrganizer, nil
	}
	return organizerAccessNone, clubRole, nil
}

func (s *Server) requireClubOrganizerRole(r *http.Request) (sqlc.ClubMemberRole, error) {
	role, err := s.actorClubMembershipRole(r)
	if err != nil {
		return "", err
	}
	if clubRoleRank(role) < clubRoleRank(sqlc.ClubMemberRoleOrganizer) {
		return role, errForbiddenClub
	}
	return role, nil
}

// requireClubContentRole: club organizer/owner membership, or platform admin/super.
func (s *Server) requireClubContentRole(r *http.Request) (sqlc.ClubMemberRole, error) {
	if ready, err := s.actorUsesCapabilityModel(r); err != nil {
		return "", err
	} else if ready {
		snap, err := s.loadActorCaps(r)
		if err != nil {
			return "", err
		}
		if capabilities.Has(snap.caps, capabilities.ClubSettings) ||
			capabilities.Has(snap.caps, capabilities.ClubContent) ||
			capabilities.Has(snap.caps, capabilities.Ratings) ||
			capabilities.Has(snap.caps, capabilities.Audit) {
			if err := s.requireReadyCap(r, firstHeld(snap.caps, capabilities.ClubSettings, capabilities.ClubContent, capabilities.Ratings, capabilities.Audit)); err != nil {
				return "", err
			}
			return sqlc.ClubMemberRoleOrganizer, nil
		}
		return "", errForbiddenClubContent
	}
	access, role, err := s.actorOrganizerAccess(r)
	if err != nil {
		return "", err
	}
	switch access {
	case organizerAccessClub, organizerAccessAdmin, organizerAccessSuper, organizerAccessFull:
		return role, nil
	default:
		if role == "" {
			return "", errForbiddenClub
		}
		return role, errForbiddenClubContent
	}
}

// requirePeopleAdminRole: platform admin/super, or club membership owner on this club.
func (s *Server) requirePeopleAdminRole(r *http.Request) (sqlc.ClubMemberRole, error) {
	if ready, err := s.actorUsesCapabilityModel(r); err != nil {
		return "", err
	} else if ready {
		snap, err := s.loadActorCaps(r)
		if err != nil {
			return "", err
		}
		if capabilities.Has(snap.caps, capabilities.ClubMembers) || capabilities.Has(snap.caps, capabilities.Applications) || capabilities.Has(snap.caps, capabilities.CreateClub) {
			if err := s.requireReadyCap(r, firstHeld(snap.caps, capabilities.ClubMembers, capabilities.Applications, capabilities.CreateClub)); err != nil {
				return "", err
			}
			return sqlc.ClubMemberRoleOwner, nil
		}
		return "", errForbiddenAdmin
	}
	access, role, err := s.actorOrganizerAccess(r)
	if err != nil {
		return "", err
	}
	switch access {
	case organizerAccessAdmin, organizerAccessSuper, organizerAccessFull:
		return role, nil
	default:
		if role == "" {
			return "", errForbiddenClub
		}
		return role, errForbiddenAdmin
	}
}

// requireClubOwnerRole keeps the name for wipe/critical callers that historically
// meant "club owner"; under the matrix this is superadmin OR club membership owner
// only when used for non-critical paths. Prefer requireSuperadminRole for wipe/analytics.
func (s *Server) requireClubOwnerRole(r *http.Request) (sqlc.ClubMemberRole, error) {
	return s.requirePeopleAdminRole(r)
}

func (s *Server) requireSuperadminRole(r *http.Request) error {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		return errUnauthorized
	}
	if ready, err := s.actorUsesCapabilityModel(r); err != nil {
		return err
	} else if ready {
		return s.requireReadyCap(r, capabilities.Wipe)
	}
	if actor.Role != sqlc.UserRoleSuperadmin {
		return errForbiddenSuper
	}
	return nil
}

func firstHeld(caps []string, wants ...string) string {
	for _, want := range wants {
		if capabilities.Has(caps, want) {
			return want
		}
	}
	if len(wants) > 0 {
		return wants[0]
	}
	return ""
}

func (s *Server) actorIsPlatformAdmin(r *http.Request) bool {
	actor := auth.UserFromContext(r.Context())
	return actor != nil && (actor.Role == sqlc.UserRoleOwner || actor.Role == sqlc.UserRoleSuperadmin)
}

func (s *Server) actorIsSuperadmin(r *http.Request) bool {
	actor := auth.UserFromContext(r.Context())
	return actor != nil && actor.Role == sqlc.UserRoleSuperadmin
}

// canAssignPlatformRole reports whether actor may set target's users.role to next.
func canAssignPlatformRole(actorRole, targetRole, next sqlc.UserRole) bool {
	if next != sqlc.UserRolePlayer && next != sqlc.UserRoleOrganizer &&
		next != sqlc.UserRoleOwner && next != sqlc.UserRoleSuperadmin {
		return false
	}
	switch actorRole {
	case sqlc.UserRoleSuperadmin:
		return true
	case sqlc.UserRoleOwner:
		// Admin: club-org / platform-org / admin — not superadmin; cannot touch superadmins.
		if targetRole == sqlc.UserRoleSuperadmin || next == sqlc.UserRoleSuperadmin {
			return false
		}
		return next == sqlc.UserRolePlayer || next == sqlc.UserRoleOrganizer || next == sqlc.UserRoleOwner
	default:
		return false
	}
}

func (s *Server) writeOwnerRoleError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, errUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
	case errors.Is(err, errForbiddenClub), errors.Is(err, errForbiddenOwner), errors.Is(err, errForbiddenAdmin):
		writeError(w, http.StatusForbidden, "forbidden", "Нужна роль администратора")
	case errors.Is(err, errForbiddenSuper):
		writeError(w, http.StatusForbidden, "forbidden", "Нужна роль супер-администратора")
	default:
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
	}
	return true
}

func (s *Server) writeClubContentRoleError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, errUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
	case errors.Is(err, errForbiddenClub), errors.Is(err, errForbiddenClubContent):
		writeError(w, http.StatusForbidden, "forbidden", "Нужна роль организатора клуба или администратора")
	default:
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
	}
	return true
}

func (s *Server) writeAdminRoleError(w http.ResponseWriter, err error) bool {
	return s.writeOwnerRoleError(w, err)
}

func (s *Server) writeSuperRoleError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, errUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется вход")
	case errors.Is(err, errForbiddenSuper), errors.Is(err, errForbiddenOwner), errors.Is(err, errForbiddenAdmin):
		writeError(w, http.StatusForbidden, "forbidden", "Нужна роль супер-администратора")
	default:
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось проверить права")
	}
	return true
}
