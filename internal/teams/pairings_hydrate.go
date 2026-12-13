package teams

import "strings"

// SidePlayers is one side of a mini-match (player + optional partner).
type SidePlayers struct {
	PlayerID  string
	PartnerID string
}

// CoalesceSidePlayers prefers rubber lineup columns; when they are empty,
// falls back to match_sides so the organizer editor shows who already plays.
func CoalesceSidePlayers(rubber, fromMatch SidePlayers) SidePlayers {
	if strings.TrimSpace(rubber.PlayerID) != "" {
		return SidePlayers{
			PlayerID:  strings.TrimSpace(rubber.PlayerID),
			PartnerID: strings.TrimSpace(rubber.PartnerID),
		}
	}
	return SidePlayers{
		PlayerID:  strings.TrimSpace(fromMatch.PlayerID),
		PartnerID: strings.TrimSpace(fromMatch.PartnerID),
	}
}
