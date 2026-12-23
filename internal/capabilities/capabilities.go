package capabilities

import (
	"sort"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
)

const (
	Tournaments   = "tournaments"
	Scores        = "scores"
	Brackets      = "brackets"
	Registrations = "registrations"
	Teams         = "teams"
	Players       = "players"
	Identity      = "identity"
	Files         = "files"
	Ratings       = "ratings"
	AnyClub       = "any_club"
	ClubSettings  = "club_settings"
	ClubContent   = "club_content"
	Audit         = "audit"
	ClubMembers   = "club_members"
	Applications  = "applications"
	CreateClub    = "create_club"
	Analytics     = "analytics"
	Wipe          = "wipe"
	Secrets       = "secrets"
)

// Catalog is the full set of assignable toggles. Editing toggles is not a capability.
var Catalog = []string{
	Tournaments, Scores, Brackets, Registrations, Teams, Players, Identity, Files, Ratings,
	AnyClub, ClubSettings, ClubContent, Audit, ClubMembers, Applications, CreateClub,
	Analytics, Wipe, Secrets,
}

var catalogSet = func() map[string]struct{} {
	out := make(map[string]struct{}, len(Catalog))
	for _, cap := range Catalog {
		out[cap] = struct{}{}
	}
	return out
}()

func Known(cap string) bool {
	_, ok := catalogSet[cap]
	return ok
}

func Normalize(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		cap := strings.ToLower(strings.TrimSpace(raw))
		if !Known(cap) {
			continue
		}
		if _, ok := seen[cap]; ok {
			continue
		}
		seen[cap] = struct{}{}
		out = append(out, cap)
	}
	sort.Strings(out)
	return out
}

func Has(caps []string, want string) bool {
	for _, cap := range caps {
		if cap == want {
			return true
		}
	}
	return false
}

func HasAny(caps []string) bool {
	return len(Normalize(caps)) > 0
}

func TournamentDesk() []string {
	return []string{Tournaments, Scores, Brackets, Registrations, Teams, Players, Identity, Files, Ratings}
}

func ClubOrganizerCaps() []string {
	return append(TournamentDesk(), ClubSettings, ClubContent, Audit)
}

func ClubOwnerCaps() []string {
	return append(ClubOrganizerCaps(), ClubMembers, Applications, CreateClub)
}

func AdminCaps() []string {
	return append(ClubOwnerCaps(), AnyClub)
}

func SuperCaps() []string {
	return append(AdminCaps(), Analytics, Wipe, Secrets)
}

func PlatformOrganizerCaps() []string {
	return append(TournamentDesk(), AnyClub)
}

// FromLegacy maps the previous role matrix onto toggles so current access is preserved.
func FromLegacy(role sqlc.UserRole, memberships []sqlc.ListUserClubMembershipsRow) []string {
	var caps []string
	switch role {
	case sqlc.UserRoleSuperadmin:
		caps = append(caps, SuperCaps()...)
	case sqlc.UserRoleOwner:
		caps = append(caps, AdminCaps()...)
	case sqlc.UserRoleOrganizer:
		caps = append(caps, PlatformOrganizerCaps()...)
	}
	for _, row := range memberships {
		if row.Status != sqlc.ClubMemberStatusActive {
			continue
		}
		switch row.Role {
		case sqlc.ClubMemberRoleOwner:
			caps = append(caps, ClubOwnerCaps()...)
		case sqlc.ClubMemberRoleOrganizer:
			caps = append(caps, ClubOrganizerCaps()...)
		}
	}
	return Normalize(caps)
}

func AccessLabel(caps []string) string {
	if Has(caps, Analytics) || Has(caps, Wipe) || Has(caps, Secrets) {
		return "super"
	}
	if Has(caps, ClubMembers) || Has(caps, Applications) || Has(caps, CreateClub) {
		return "admin"
	}
	if Has(caps, ClubSettings) || Has(caps, ClubContent) || Has(caps, Audit) {
		return "club"
	}
	if HasAny(caps) {
		return "tournament"
	}
	return "none"
}
