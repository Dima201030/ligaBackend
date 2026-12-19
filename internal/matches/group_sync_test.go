package matches

import (
	"reflect"
	"testing"
)

func TestReconcileGroupRostersAddsToSmallestGroup(t *testing.T) {
	groups := [][]string{
		{"a1", "a2", "a3"},
		{"b1", "b2", "b3", "b4"},
		{"c1", "c2", "c3", "c4"},
	}
	confirmed := []string{"a1", "a2", "a3", "b1", "b2", "b3", "b4", "c1", "c2", "c3", "c4", "sergeeva"}
	got := reconcileGroupRosters(groups, confirmed)
	want := [][]string{
		{"a1", "a2", "a3", "sergeeva"},
		{"b1", "b2", "b3", "b4"},
		{"c1", "c2", "c3", "c4"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestReconcileGroupRostersDropsWithdrawnAndMergesShortGroup(t *testing.T) {
	groups := [][]string{
		{"a1", "a2"},
		{"b1", "b2", "b3"},
	}
	got := reconcileGroupRosters(groups, []string{"a1", "b1", "b2", "b3"})
	want := [][]string{
		{"b1", "b2", "b3", "a1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

func TestGroupRostersMatchDetectsMissingPlayer(t *testing.T) {
	groups := [][]string{{"a1", "a2"}, {"b1", "b2"}}
	if groupRostersMatch(groups, nil, []string{"a1", "a2", "b1", "b2"}, nil) != true {
		t.Fatal("expected match")
	}
	if groupRostersMatch(groups, nil, []string{"a1", "a2", "b1", "b2", "c1"}, nil) {
		t.Fatal("expected mismatch when a confirmed player is missing from groups")
	}
}
