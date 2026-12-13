package teams

import "testing"

// Mirrors buildTeamTie public redaction: blind hides until both sides published;
// open never hides via lineup mode alone.
func publicLineupHidden(lineupMode string, homePublished, awayPublished bool) bool {
	return lineupMode == "blind" && !(homePublished && awayPublished)
}

func TestPublicLineupHidden(t *testing.T) {
	t.Parallel()
	if publicLineupHidden("open", false, false) {
		t.Fatal("open mode must expose pairings without publish flags")
	}
	if !publicLineupHidden("blind", false, false) {
		t.Fatal("blind unpublished must hide")
	}
	if !publicLineupHidden("blind", true, false) {
		t.Fatal("blind with one side published must hide")
	}
	if publicLineupHidden("blind", true, true) {
		t.Fatal("blind with both published must show")
	}
}
