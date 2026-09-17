package matchmaking

import (
	"testing"

	"github.com/google/uuid"

	"bematchservice/internal/match"
)

func matchForTeams(team1, team2 []int) match.Match {
	m := match.Match{}
	for _, rating := range team1 {
		m.Players = append(m.Players, match.Player{PlayerID: uuid.New(), Team: 1, RatingAtMatch: rating})
	}
	for _, rating := range team2 {
		m.Players = append(m.Players, match.Player{PlayerID: uuid.New(), Team: 2, RatingAtMatch: rating})
	}
	return m
}

func TestApplyDeltaClamps(t *testing.T) {
	if got := ApplyDelta(800, 25, true); got != 825 {
		t.Fatalf("win 800 = %d", got)
	}
	if got := ApplyDelta(800, 25, false); got != 775 {
		t.Fatalf("loss 800 = %d", got)
	}
	if got := ApplyDelta(10, 25, false); got != 0 {
		t.Fatalf("clamp low = %d", got)
	}
	if got := ApplyDelta(2990, 25, true); got != 3000 {
		t.Fatalf("clamp high = %d", got)
	}
}

func TestPickWinnerHigherAvg(t *testing.T) {
	m := matchForTeams(
		[]int{800, 800, 800, 800, 800},
		[]int{1200, 1200, 1200, 1200, 1200},
	)
	if got := pickWinner(m); got != 2 {
		t.Fatalf("winner = %d, want 2", got)
	}
}

func TestPickWinnerTieGoesToTeam1(t *testing.T) {
	m := matchForTeams(
		[]int{1000, 1000, 1000, 1000, 1000},
		[]int{1000, 1000, 1000, 1000, 1000},
	)
	if got := pickWinner(m); got != 1 {
		t.Fatalf("winner = %d, want 1", got)
	}
}
