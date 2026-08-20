package matchmaking

import (
	"fmt"
	"testing"

	"bematchservice/internal/queue"

	"github.com/google/uuid"
)

func TestSelectPlayersPicksClosestToMedian(t *testing.T) {
	ids := make([]uuid.UUID, 12)
	for i := range ids {
		ids[i] = uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1))
	}

	cands := []queue.Candidate{
		{PlayerID: ids[0], Rating: 800, JoinedAtMs: 1},
		{PlayerID: ids[1], Rating: 1940, JoinedAtMs: 2},
		{PlayerID: ids[2], Rating: 1400, JoinedAtMs: 3},
		{PlayerID: ids[3], Rating: 1420, JoinedAtMs: 4},
		{PlayerID: ids[4], Rating: 1380, JoinedAtMs: 5},
		{PlayerID: ids[5], Rating: 1440, JoinedAtMs: 6},
		{PlayerID: ids[6], Rating: 1360, JoinedAtMs: 7},
		{PlayerID: ids[7], Rating: 1460, JoinedAtMs: 8},
		{PlayerID: ids[8], Rating: 1340, JoinedAtMs: 9},
		{PlayerID: ids[9], Rating: 1480, JoinedAtMs: 10},
		{PlayerID: ids[10], Rating: 1320, JoinedAtMs: 11},
		{PlayerID: ids[11], Rating: 1500, JoinedAtMs: 12},
	}

	got := SelectPlayers(cands, 10)
	if len(got) != 10 {
		t.Fatalf("got %d players, want 10", len(got))
	}
	for _, c := range got {
		if c.PlayerID == ids[0] || c.PlayerID == ids[1] {
			t.Fatalf("selected extreme rating player %s (%d)", c.PlayerID, c.Rating)
		}
	}
}

func TestSnakeTeamsBalancesSides(t *testing.T) {
	cands := make([]queue.Candidate, 10)
	for i := 0; i < 10; i++ {
		cands[i] = queue.Candidate{
			PlayerID: uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:   1000 + (9-i)*100,
		}
	}

	got := SnakeTeams(cands)
	if len(got) != 10 {
		t.Fatalf("got %d assignments, want 10", len(got))
	}

	team1, team2 := 0, 0
	sum1, sum2 := 0, 0
	counts := map[int]int{}
	for _, a := range got {
		counts[a.Team]++
		if a.Team == 1 {
			team1++
			sum1 += a.Rating
		} else {
			team2++
			sum2 += a.Rating
		}
	}
	if team1 != 5 || team2 != 5 {
		t.Fatalf("team sizes %d/%d, want 5/5 (%v)", team1, team2, counts)
	}
	diff := sum1 - sum2
	if diff < 0 {
		diff = -diff
	}
	if diff > 200 {
		t.Fatalf("team rating totals too far apart: %d vs %d", sum1, sum2)
	}
}

func TestSelectPlayersNilWhenShort(t *testing.T) {
	if got := SelectPlayers(nil, MatchSize); got != nil {
		t.Fatalf("expected nil, got %#v", got)
	}
}

func twoDigit(n int) string {
	return fmt.Sprintf("%02d", n)
}
