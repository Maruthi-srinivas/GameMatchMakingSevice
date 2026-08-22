package matchmaking

import (
	"fmt"
	"testing"

	"bematchservice/internal/queue"

	"github.com/google/uuid"
)

func testMMR(now int64) MMRConfig {
	return MMRConfig{
		BaseRange:            300,
		ExpandEveryMs:        5000,
		ExpandBy:             50,
		MaxRange:             2000,
		NowMs:                now,
		LatencyBase:          50,
		LatencyExpandEveryMs: 5000,
		LatencyExpandBy:      50,
		LatencyMax:           400,
		LatencyWeight:        2,
	}
}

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

	got := SelectPlayers(cands, 10, testMMR(100))
	if len(got) != 10 {
		t.Fatalf("got %d players, want 10", len(got))
	}
	for _, c := range got {
		if c.PlayerID == ids[0] || c.PlayerID == ids[1] {
			t.Fatalf("selected extreme rating player %s (%d)", c.PlayerID, c.Rating)
		}
	}
}

func TestSelectPlayersWaitsWhenBandsAreSplit(t *testing.T) {
	cands := make([]queue.Candidate, 10)
	for i := 0; i < 5; i++ {
		cands[i] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     800 + i*10,
			JoinedAtMs: int64(i + 1),
		}
		cands[i+5] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+11)),
			Rating:     1800 + i*10,
			JoinedAtMs: int64(i + 6),
		}
	}
	cfg := MMRConfig{BaseRange: 100, ExpandEveryMs: 5000, ExpandBy: 50, MaxRange: 2000, NowMs: 20}
	if got := SelectPlayers(cands, 10, cfg); got != nil {
		t.Fatalf("expected no match while bands are split, got %d", len(got))
	}
}

func TestSelectPlayersExpandsWindowWithWait(t *testing.T) {
	cands := make([]queue.Candidate, 10)
	for i := 0; i < 5; i++ {
		cands[i] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     800 + i*10,
			JoinedAtMs: 1,
		}
		cands[i+5] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+11)),
			Rating:     1800 + i*10,
			JoinedAtMs: 1,
		}
	}
	cfg := MMRConfig{BaseRange: 100, ExpandEveryMs: 5000, ExpandBy: 50, MaxRange: 2000, NowMs: 1 + 100000}
	got := SelectPlayers(cands, 10, cfg)
	if len(got) != 10 {
		t.Fatalf("got %d after window expand, want 10", len(got))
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
	if got := SelectPlayers(nil, MatchSize, testMMR(100)); got != nil {
		t.Fatalf("expected nil, got %#v", got)
	}
}

func TestSelectUnitsKeepsPartyTogether(t *testing.T) {
	partyID := uuid.MustParse("00000000-0000-4000-8000-0000000000aa")
	var cands []queue.Candidate
	for i := 0; i < 3; i++ {
		cands = append(cands, queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     900,
			JoinedAtMs: 1,
			PartyID:    partyID,
		})
	}
	for i := 3; i < 10; i++ {
		cands = append(cands, queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     910,
			JoinedAtMs: 2,
		})
	}
	units := GroupUnits(cands)
	packed := SelectUnits(units, 10, testMMR(50))
	if FlattenCount(packed) != 10 {
		t.Fatalf("packed %d players, want 10", FlattenCount(packed))
	}
	as := AssignPartyTeams(packed)
	team := 0
	count := 0
	for _, a := range as {
		if a.PartyID != partyID {
			continue
		}
		if team == 0 {
			team = a.Team
		}
		if a.Team != team {
			t.Fatalf("party split across teams")
		}
		count++
	}
	if count != 3 {
		t.Fatalf("party members assigned %d, want 3", count)
	}
}

func TestSelectUnitsSkipsPartyLargerThanFive(t *testing.T) {
	partyID := uuid.MustParse("00000000-0000-4000-8000-0000000000bb")
	var cands []queue.Candidate
	for i := 0; i < 6; i++ {
		cands = append(cands, queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     1000,
			JoinedAtMs: 1,
			PartyID:    partyID,
		})
	}
	for i := 6; i < 16; i++ {
		cands = append(cands, queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     1010,
			JoinedAtMs: 2,
		})
	}
	packed := SelectUnits(GroupUnits(cands), 10, testMMR(50))
	for _, u := range packed {
		if u.PartyID == partyID {
			t.Fatalf("selected party larger than 5")
		}
	}
	if FlattenCount(packed) != 10 {
		t.Fatalf("got %d solos, want 10", FlattenCount(packed))
	}
}

func TestComputeQuality(t *testing.T) {
	q := ComputeQuality([]Assignment{
		{Rating: 1000, LatencyMs: 30, Team: 1},
		{Rating: 1100, LatencyMs: 40, Team: 1},
		{Rating: 1000, LatencyMs: 30, Team: 2},
		{Rating: 1100, LatencyMs: 40, Team: 2},
	})
	if q.RatingSpread != 100 {
		t.Fatalf("spread %d want 100", q.RatingSpread)
	}
	if q.TeamDelta != 0 {
		t.Fatalf("delta %d want 0", q.TeamDelta)
	}
	if q.LatencySpread != 10 {
		t.Fatalf("latency spread %d want 10", q.LatencySpread)
	}
	if q.AvgLatency != 35 {
		t.Fatalf("avg latency %d want 35", q.AvgLatency)
	}
	if q.Score != 1000-100-10 {
		t.Fatalf("score %d want 890", q.Score)
	}
}

func TestSelectPlayersWaitsWhenPingBandsAreSplit(t *testing.T) {
	cands := make([]queue.Candidate, 10)
	for i := 0; i < 5; i++ {
		cands[i] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     800 + i*10,
			LatencyMs:  30,
			JoinedAtMs: int64(i + 1),
		}
		cands[i+5] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+11)),
			Rating:     800 + i*10,
			LatencyMs:  160,
			JoinedAtMs: int64(i + 6),
		}
	}
	cfg := MMRConfig{BaseRange: 300, ExpandEveryMs: 5000, ExpandBy: 50, MaxRange: 2000, NowMs: 20, LatencyBase: 50, LatencyExpandEveryMs: 5000, LatencyExpandBy: 50, LatencyMax: 400}
	if got := SelectPlayers(cands, 10, cfg); got != nil {
		t.Fatalf("expected no match while ping bands are split, got %d", len(got))
	}
}

func TestSelectPlayersExpandsPingWindowWithWait(t *testing.T) {
	cands := make([]queue.Candidate, 10)
	for i := 0; i < 5; i++ {
		cands[i] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     800 + i*10,
			LatencyMs:  30,
			JoinedAtMs: 1,
		}
		cands[i+5] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+11)),
			Rating:     800 + i*10,
			LatencyMs:  160,
			JoinedAtMs: 1,
		}
	}
	cfg := MMRConfig{BaseRange: 300, ExpandEveryMs: 5000, ExpandBy: 50, MaxRange: 2000, NowMs: 1 + 20000, LatencyBase: 50, LatencyExpandEveryMs: 5000, LatencyExpandBy: 50, LatencyMax: 400}
	got := SelectPlayers(cands, 10, cfg)
	if len(got) != 10 {
		t.Fatalf("got %d after ping window expand, want 10", len(got))
	}
}

func TestSelectPlayersPrefersCloserPingCluster(t *testing.T) {
	cands := make([]queue.Candidate, 20)
	for i := 0; i < 10; i++ {
		cands[i] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     1000,
			LatencyMs:  30,
			JoinedAtMs: int64(i + 1),
		}
		cands[i+10] = queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+11)),
			Rating:     1000,
			LatencyMs:  80,
			JoinedAtMs: int64(i + 20),
		}
	}
	got := SelectPlayers(cands, 10, testMMR(50))
	if len(got) != 10 {
		t.Fatalf("got %d, want 10", len(got))
	}
	for _, c := range got {
		if c.LatencyMs != 30 {
			t.Fatalf("selected ping %d, want the 30ms cluster", c.LatencyMs)
		}
	}
}

func TestSelectUnitsFiltersSolosByPartyPing(t *testing.T) {
	partyID := uuid.MustParse("00000000-0000-4000-8000-0000000000cc")
	var cands []queue.Candidate
	for i := 0; i < 3; i++ {
		cands = append(cands, queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     900,
			LatencyMs:  30,
			JoinedAtMs: 1,
			PartyID:    partyID,
		})
	}
	for i := 3; i < 10; i++ {
		cands = append(cands, queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     910,
			LatencyMs:  32,
			JoinedAtMs: 2,
		})
	}
	for i := 10; i < 15; i++ {
		cands = append(cands, queue.Candidate{
			PlayerID:   uuid.MustParse("00000000-0000-4000-8000-0000000000" + twoDigit(i+1)),
			Rating:     905,
			LatencyMs:  170,
			JoinedAtMs: 3,
		})
	}
	packed := SelectUnits(GroupUnits(cands), 10, testMMR(50))
	if FlattenCount(packed) != 10 {
		t.Fatalf("packed %d players, want 10", FlattenCount(packed))
	}
	as := AssignPartyTeams(packed)
	partyTeam := 0
	partyCount := 0
	for _, a := range as {
		if a.LatencyMs > 50 {
			t.Fatalf("high-ping solo %s leaked into match", a.PlayerID)
		}
		if a.PartyID != partyID {
			continue
		}
		if partyTeam == 0 {
			partyTeam = a.Team
		}
		if a.Team != partyTeam {
			t.Fatalf("party split across teams")
		}
		partyCount++
	}
	if partyCount != 3 {
		t.Fatalf("party members assigned %d, want 3", partyCount)
	}
}

func twoDigit(n int) string {
	return fmt.Sprintf("%02d", n)
}
