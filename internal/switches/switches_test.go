package switches

import "testing"

func TestTabForOrganizerAPI(t *testing.T) {
	cases := map[string]string{
		"/api/organizer/tournaments":                   "tournaments",
		"/api/organizer/tournaments/abc/registrations": "tournaments",
		"/api/organizer/matches":                       "matches",
		"/api/organizer/tournaments/abc/matches":       "matches",
		"/api/organizer/tournaments/abc/bracket":       "bracket",
		"/api/organizer/players":                       "players",
		"/api/organizer/applications":                  "applications",
		"/api/organizer/news":                          "content",
		"/api/organizer/audit-logs":                    "audit",
		"/api/organizer/analytics/summary":             "analytics",
		"/api/organizer/players/abc/capabilities":      "admins",
		"/api/organizer/switches":                      "",
		"/api/organizer/courts":                        "clubs",
	}
	for path, want := range cases {
		if got := TabForOrganizerAPI(path); got != want {
			t.Fatalf("%s: got %q want %q", path, got, want)
		}
	}
}

func TestKnownKind(t *testing.T) {
	if !KnownKind("tab") || !KnownKind("tournament") || KnownKind("nope") {
		t.Fatal("kind catalog mismatch")
	}
}
