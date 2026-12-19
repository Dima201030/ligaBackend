package matches

import (
	"context"
	"errors"
	"sort"

	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// SyncGroupsWithConfirmedRoster brings an unlocked groups+playoff draw in line
// with confirmed registrations. Generate snapshots the roster into matches, so
// adding or removing a confirmed player otherwise leaves the groups stale.
//
// No-op (changed=false) when the tournament is not groups_playoff, no bracket
// exists yet, a match already has a result, pairs are incomplete, or the group
// roster already matches the confirmed field.
//
// Existing group letters are kept: withdrawn players leave their group, and a
// newly confirmed player joins the smallest group. The draw is rebuilt and
// returned to draft, same as ReassignGroups.
func SyncGroupsWithConfirmedRoster(ctx context.Context, store *db.Store, tournamentID, actorID pgtype.UUID) (bool, error) {
	tour, err := store.Queries.GetTournamentByID(ctx, tournamentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, ErrTournamentNotFound
		}
		return false, err
	}
	if tour.Type == sqlc.TournamentTypeTeams {
		return false, nil
	}
	if tour.Format != sqlc.TournamentFormatGroupsPlayoff {
		return false, nil
	}
	if tour.BracketStatus == sqlc.BracketStatusNone {
		return false, nil
	}

	results, err := store.Queries.CountResultMatches(ctx, tournamentID)
	if err != nil {
		return false, err
	}
	if results > 0 {
		return false, nil
	}

	regs, err := store.Queries.ListConfirmedRegistrationsForBracket(ctx, tournamentID)
	if err != nil {
		return false, err
	}
	if len(regs) < 2 {
		return false, nil
	}
	if err := requireCompletePairs(tour.Type, regs); err != nil {
		return false, nil
	}

	current, partners, err := loadGroupRosters(ctx, store, tournamentID)
	if err != nil {
		return false, err
	}
	if len(current) == 0 {
		return false, nil
	}

	confirmed := make([]string, 0, len(regs))
	wantPartner := make(map[string]string, len(regs))
	for _, reg := range regs {
		id := uuidString(reg.PlayerID)
		confirmed = append(confirmed, id)
		if reg.PartnerID.Valid {
			wantPartner[id] = uuidString(reg.PartnerID)
		}
	}
	if groupRostersMatch(current, partners, confirmed, wantPartner) {
		return false, nil
	}

	next := reconcileGroupRosters(current, confirmed)
	qualifiers := inferQualifiersPerGroup(ctx, store.Queries, tournamentID)

	if groupsReadyToReassign(next) {
		_, _, err = ReassignGroups(ctx, store, ReassignGroupsInput{
			TournamentID:       tournamentID,
			Groups:             next,
			QualifiersPerGroup: qualifiers,
			ActorID:            actorID,
		})
		if err != nil {
			return false, err
		}
		return true, nil
	}

	groupSize := largestGroupSize(current)
	_, _, err = Generate(ctx, store, GenerateInput{
		TournamentID:       tournamentID,
		ThirdPlace:         tour.BracketThirdPlace,
		GroupSize:          groupSize,
		QualifiersPerGroup: qualifiers,
		Seeding:            "seed",
		ActorID:            actorID,
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

func loadGroupRosters(ctx context.Context, store *db.Store, tournamentID pgtype.UUID) ([][]string, map[string]string, error) {
	matchRows, err := store.Queries.ListMatchesByTournament(ctx, tournamentID)
	if err != nil {
		return nil, nil, err
	}
	sides, err := store.Queries.ListMatchSidesByTournament(ctx, tournamentID)
	if err != nil {
		return nil, nil, err
	}
	sidesByMatch := make(map[string][]sqlc.MatchSide, len(matchRows))
	for _, side := range sides {
		key := uuidString(side.MatchID)
		sidesByMatch[key] = append(sidesByMatch[key], side)
	}

	byLetter := map[string][]string{}
	seen := map[string]map[string]struct{}{}
	partners := map[string]string{}
	var letters []string
	for _, match := range matchRows {
		if match.Stage != "group" {
			continue
		}
		letter := groupLetterFromKey(match.BracketKey)
		if letter == "" {
			continue
		}
		if _, ok := byLetter[letter]; !ok {
			letters = append(letters, letter)
			byLetter[letter] = nil
			seen[letter] = map[string]struct{}{}
		}
		for _, side := range sidesByMatch[uuidString(match.ID)] {
			if !side.PlayerID.Valid {
				continue
			}
			id := uuidString(side.PlayerID)
			if _, dup := seen[letter][id]; dup {
				continue
			}
			seen[letter][id] = struct{}{}
			byLetter[letter] = append(byLetter[letter], id)
			if side.PartnerID.Valid {
				partners[id] = uuidString(side.PartnerID)
			}
		}
	}
	sort.Strings(letters)
	out := make([][]string, 0, len(letters))
	for _, letter := range letters {
		out = append(out, byLetter[letter])
	}
	return out, partners, nil
}

func groupRostersMatch(groups [][]string, partners map[string]string, confirmed []string, wantPartner map[string]string) bool {
	have := map[string]struct{}{}
	for _, group := range groups {
		for _, id := range group {
			have[id] = struct{}{}
			if partners[id] != wantPartner[id] {
				return false
			}
		}
	}
	if len(have) != len(confirmed) {
		return false
	}
	for _, id := range confirmed {
		if _, ok := have[id]; !ok {
			return false
		}
	}
	return true
}

// reconcileGroupRosters keeps current group letters, drops players who are no
// longer confirmed, and places each newly confirmed player into the smallest
// group (stable letter order on ties). Undersized groups are merged so every
// remaining group still has at least two players.
func reconcileGroupRosters(groups [][]string, confirmed []string) [][]string {
	want := make(map[string]struct{}, len(confirmed))
	for _, id := range confirmed {
		want[id] = struct{}{}
	}
	present := map[string]struct{}{}
	next := make([][]string, 0, len(groups))
	for _, group := range groups {
		kept := make([]string, 0, len(group))
		for _, id := range group {
			if _, ok := want[id]; !ok {
				continue
			}
			if _, dup := present[id]; dup {
				continue
			}
			present[id] = struct{}{}
			kept = append(kept, id)
		}
		next = append(next, kept)
	}
	for _, id := range confirmed {
		if _, ok := present[id]; ok {
			continue
		}
		if len(next) == 0 {
			next = append(next, []string{id})
			present[id] = struct{}{}
			continue
		}
		idx := smallestGroupIndex(next)
		next[idx] = append(next[idx], id)
		present[id] = struct{}{}
	}
	return mergeUndersizedGroups(next)
}

func smallestGroupIndex(groups [][]string) int {
	best := 0
	for i := 1; i < len(groups); i++ {
		if len(groups[i]) < len(groups[best]) {
			best = i
		}
	}
	return best
}

func mergeUndersizedGroups(groups [][]string) [][]string {
	for {
		short := -1
		for i, group := range groups {
			if len(group) > 0 && len(group) < 2 {
				short = i
				break
			}
			if len(group) == 0 {
				short = i
				break
			}
		}
		if short < 0 {
			return compactGroups(groups)
		}
		if len(groups[short]) == 0 {
			groups = append(groups[:short], groups[short+1:]...)
			if len(groups) == 0 {
				return groups
			}
			continue
		}
		donor := -1
		for i, group := range groups {
			if i == short {
				continue
			}
			if donor < 0 || len(group) < len(groups[donor]) {
				donor = i
			}
		}
		if donor < 0 {
			return compactGroups(groups)
		}
		groups[donor] = append(groups[donor], groups[short]...)
		groups = append(groups[:short], groups[short+1:]...)
	}
}

func compactGroups(groups [][]string) [][]string {
	out := make([][]string, 0, len(groups))
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		out = append(out, group)
	}
	return out
}

func groupsReadyToReassign(groups [][]string) bool {
	if len(groups) < 2 {
		return false
	}
	for _, group := range groups {
		if len(group) < 2 {
			return false
		}
	}
	return true
}

func largestGroupSize(groups [][]string) int {
	max := 0
	for _, group := range groups {
		if len(group) > max {
			max = len(group)
		}
	}
	if max < 2 {
		return 4
	}
	return max
}
