package capabilities

import (
	"testing"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
)

func TestFromLegacyPreservesMatrix(t *testing.T) {
	player := FromLegacy(sqlc.UserRolePlayer, nil)
	if len(player) != 0 {
		t.Fatalf("player caps=%v", player)
	}
	org := FromLegacy(sqlc.UserRoleOrganizer, nil)
	if !Has(org, Tournaments) || !Has(org, AnyClub) || Has(org, ClubContent) || Has(org, Analytics) {
		t.Fatalf("platform organizer caps=%v", org)
	}
	admin := FromLegacy(sqlc.UserRoleOwner, nil)
	if !Has(admin, ClubMembers) || Has(admin, Analytics) || Has(admin, Wipe) {
		t.Fatalf("admin caps=%v", admin)
	}
	super := FromLegacy(sqlc.UserRoleSuperadmin, nil)
	if !Has(super, Analytics) || !Has(super, Wipe) || !Has(super, Secrets) {
		t.Fatalf("super caps=%v", super)
	}
	clubOrg := FromLegacy(sqlc.UserRolePlayer, []sqlc.ListUserClubMembershipsRow{{
		Role: sqlc.ClubMemberRoleOrganizer, Status: sqlc.ClubMemberStatusActive,
	}})
	if !Has(clubOrg, ClubContent) || Has(clubOrg, AnyClub) || Has(clubOrg, ClubMembers) {
		t.Fatalf("club organizer caps=%v", clubOrg)
	}
}

func TestNormalizeRejectsUnknown(t *testing.T) {
	got := Normalize([]string{"Scores", "edit_toggles", "scores", "nope"})
	if len(got) != 1 || got[0] != Scores {
		t.Fatalf("got=%v", got)
	}
}
