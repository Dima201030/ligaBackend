package matches

import (
	"testing"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
)

func TestPlayoffStageAndResultLock(t *testing.T) {
	if !playoffStage("playoff") || !playoffStage("main") || playoffStage("group") {
		t.Fatal("playoff stages")
	}
	if !matchHasResult(sqlc.MatchStatusCompleted) || matchHasResult(sqlc.MatchStatusScheduled) {
		t.Fatal("result lock")
	}
}
