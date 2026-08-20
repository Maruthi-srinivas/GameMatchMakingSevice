package matchmaking

import (
	"sort"

	"bematchservice/internal/queue"

	"github.com/google/uuid"
)

const MatchSize = 10

var snakeOrder = []int{1, 2, 2, 1, 1, 2, 2, 1, 1, 2}

type Assignment struct {
	PlayerID uuid.UUID
	Rating   int
	Team     int
}

func SelectPlayers(cands []queue.Candidate, n int) []queue.Candidate {
	if n <= 0 || len(cands) < n {
		return nil
	}

	median := medianRating(cands)
	sorted := append([]queue.Candidate(nil), cands...)
	sort.SliceStable(sorted, func(i, j int) bool {
		di := abs(sorted[i].Rating - median)
		dj := abs(sorted[j].Rating - median)
		if di != dj {
			return di < dj
		}
		if sorted[i].JoinedAtMs != sorted[j].JoinedAtMs {
			return sorted[i].JoinedAtMs < sorted[j].JoinedAtMs
		}
		return sorted[i].PlayerID.String() < sorted[j].PlayerID.String()
	})
	return sorted[:n]
}

func SnakeTeams(cands []queue.Candidate) []Assignment {
	sorted := append([]queue.Candidate(nil), cands...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Rating != sorted[j].Rating {
			return sorted[i].Rating > sorted[j].Rating
		}
		return sorted[i].PlayerID.String() < sorted[j].PlayerID.String()
	})

	out := make([]Assignment, 0, len(sorted))
	for i, c := range sorted {
		team := 1
		if i < len(snakeOrder) {
			team = snakeOrder[i]
		} else if i%2 == 1 {
			team = 2
		}
		out = append(out, Assignment{
			PlayerID: c.PlayerID,
			Rating:   c.Rating,
			Team:     team,
		})
	}
	return out
}

func medianRating(cands []queue.Candidate) int {
	if len(cands) == 0 {
		return 0
	}
	rs := make([]int, len(cands))
	for i, c := range cands {
		rs[i] = c.Rating
	}
	sort.Ints(rs)
	mid := len(rs) / 2
	if len(rs)%2 == 0 {
		return (rs[mid-1] + rs[mid]) / 2
	}
	return rs[mid]
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
