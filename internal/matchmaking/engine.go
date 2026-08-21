package matchmaking

import (
	"sort"
	"time"

	"bematchservice/internal/queue"

	"github.com/google/uuid"
)

const MatchSize = 10
const MaxPartySize = 5

var snakeOrder = []int{1, 2, 2, 1, 1, 2, 2, 1, 1, 2}

type MMRConfig struct {
	BaseRange            int
	ExpandEveryMs        int64
	ExpandBy             int
	MaxRange             int
	NowMs                int64
	LatencyBase          int
	LatencyExpandEveryMs int64
	LatencyExpandBy      int
	LatencyMax           int
	LatencyWeight        int
}

func DefaultMMR() MMRConfig {
	return MMRConfig{
		BaseRange:            300,
		ExpandEveryMs:        5000,
		ExpandBy:             50,
		MaxRange:             2000,
		LatencyBase:          50,
		LatencyExpandEveryMs: 5000,
		LatencyExpandBy:      50,
		LatencyMax:           400,
		LatencyWeight:        2,
	}
}

func (c MMRConfig) now() int64 {
	if c.NowMs > 0 {
		return c.NowMs
	}
	return time.Now().UnixMilli()
}

func RatingWindow(waitMs int64, cfg MMRConfig) int {
	if waitMs < 0 {
		waitMs = 0
	}
	base := cfg.BaseRange
	if base <= 0 {
		base = 300
	}
	maxRange := cfg.MaxRange
	if maxRange <= 0 {
		maxRange = 2000
	}
	expandEvery := cfg.ExpandEveryMs
	if expandEvery <= 0 {
		expandEvery = 5000
	}
	expandBy := cfg.ExpandBy
	if expandBy < 0 {
		expandBy = 0
	}
	steps := waitMs / expandEvery
	win := base + int(steps)*expandBy
	if win > maxRange {
		return maxRange
	}
	return win
}

func LatencyWindow(waitMs int64, cfg MMRConfig) int {
	if waitMs < 0 {
		waitMs = 0
	}
	base := cfg.LatencyBase
	if base <= 0 {
		base = 50
	}
	maxRange := cfg.LatencyMax
	if maxRange <= 0 {
		maxRange = 400
	}
	expandEvery := cfg.LatencyExpandEveryMs
	if expandEvery <= 0 {
		expandEvery = 5000
	}
	expandBy := cfg.LatencyExpandBy
	if expandBy <= 0 {
		expandBy = 50
	}
	steps := waitMs / expandEvery
	win := base + int(steps)*expandBy
	if win > maxRange {
		return maxRange
	}
	return win
}

func matchCost(ratingDiff, latencyDiff int, cfg MMRConfig) int {
	w := cfg.LatencyWeight
	if w <= 0 {
		w = 2
	}
	return abs(ratingDiff) + w*abs(latencyDiff)
}

type Assignment struct {
	PlayerID  uuid.UUID
	Rating    int
	LatencyMs int
	Team      int
	PartyID   uuid.UUID
}

type Quality struct {
	Score         int
	RatingSpread  int
	TeamDelta     int
	Team1Avg      int
	Team2Avg      int
	AvgLatency    int
	LatencySpread int
}

type Unit struct {
	PartyID    uuid.UUID
	Members    []queue.Candidate
	Size       int
	AvgRating  int
	AvgLatency int
	JoinedAtMs int64
}

func SelectPlayers(cands []queue.Candidate, n int, cfg MMRConfig) []queue.Candidate {
	if n <= 0 || len(cands) < n {
		return nil
	}
	now := cfg.now()
	seeds := append([]queue.Candidate(nil), cands...)
	sort.SliceStable(seeds, func(i, j int) bool {
		if seeds[i].JoinedAtMs != seeds[j].JoinedAtMs {
			return seeds[i].JoinedAtMs < seeds[j].JoinedAtMs
		}
		return seeds[i].PlayerID.String() < seeds[j].PlayerID.String()
	})

	for _, seed := range seeds {
		win := RatingWindow(now-seed.JoinedAtMs, cfg)
		latWin := LatencyWindow(now-seed.JoinedAtMs, cfg)
		var eligible []queue.Candidate
		for _, c := range cands {
			if abs(c.Rating-seed.Rating) <= win && abs(c.LatencyMs-seed.LatencyMs) <= latWin {
				eligible = append(eligible, c)
			}
		}
		if len(eligible) < n {
			continue
		}
		sort.SliceStable(eligible, func(i, j int) bool {
			ci := matchCost(eligible[i].Rating-seed.Rating, eligible[i].LatencyMs-seed.LatencyMs, cfg)
			cj := matchCost(eligible[j].Rating-seed.Rating, eligible[j].LatencyMs-seed.LatencyMs, cfg)
			if ci != cj {
				return ci < cj
			}
			di := abs(eligible[i].Rating - seed.Rating)
			dj := abs(eligible[j].Rating - seed.Rating)
			if di != dj {
				return di < dj
			}
			if eligible[i].JoinedAtMs != eligible[j].JoinedAtMs {
				return eligible[i].JoinedAtMs < eligible[j].JoinedAtMs
			}
			return eligible[i].PlayerID.String() < eligible[j].PlayerID.String()
		})
		return eligible[:n]
	}
	return nil
}

func GroupUnits(cands []queue.Candidate) []Unit {
	parties := map[uuid.UUID][]queue.Candidate{}
	var solos []queue.Candidate
	var partyOrder []uuid.UUID
	seenParty := map[uuid.UUID]struct{}{}
	for _, c := range cands {
		if c.PartyID == uuid.Nil {
			solos = append(solos, c)
			continue
		}
		if _, ok := seenParty[c.PartyID]; !ok {
			partyOrder = append(partyOrder, c.PartyID)
			seenParty[c.PartyID] = struct{}{}
		}
		parties[c.PartyID] = append(parties[c.PartyID], c)
	}

	out := make([]Unit, 0, len(solos)+len(partyOrder))
	for _, pid := range partyOrder {
		out = append(out, makeUnit(pid, parties[pid]))
	}
	for _, c := range solos {
		out = append(out, makeUnit(uuid.Nil, []queue.Candidate{c}))
	}
	return out
}

func makeUnit(partyID uuid.UUID, members []queue.Candidate) Unit {
	sum := 0
	latSum := 0
	joined := int64(0)
	for i, m := range members {
		sum += m.Rating
		latSum += m.LatencyMs
		if i == 0 || m.JoinedAtMs < joined {
			joined = m.JoinedAtMs
		}
	}
	avg := 0
	avgLat := 0
	if len(members) > 0 {
		avg = sum / len(members)
		avgLat = latSum / len(members)
	}
	return Unit{
		PartyID:    partyID,
		Members:    members,
		Size:       len(members),
		AvgRating:  avg,
		AvgLatency: avgLat,
		JoinedAtMs: joined,
	}
}

func SelectUnits(units []Unit, n int, cfg MMRConfig) []Unit {
	if n <= 0 {
		return nil
	}
	var usable []Unit
	for _, u := range units {
		if u.Size > 0 && u.Size <= MaxPartySize {
			usable = append(usable, u)
		}
	}
	total := 0
	for _, u := range usable {
		total += u.Size
	}
	if total < n {
		return nil
	}

	now := cfg.now()
	seeds := append([]Unit(nil), usable...)
	sort.SliceStable(seeds, func(i, j int) bool {
		if seeds[i].JoinedAtMs != seeds[j].JoinedAtMs {
			return seeds[i].JoinedAtMs < seeds[j].JoinedAtMs
		}
		return seeds[i].PartyID.String() < seeds[j].PartyID.String()
	})

	for _, seed := range seeds {
		win := RatingWindow(now-seed.JoinedAtMs, cfg)
		latWin := LatencyWindow(now-seed.JoinedAtMs, cfg)
		var eligible []Unit
		for _, u := range usable {
			if abs(u.AvgRating-seed.AvgRating) <= win && abs(u.AvgLatency-seed.AvgLatency) <= latWin {
				eligible = append(eligible, u)
			}
		}
		packed := packUnits(eligible, seed, n, cfg)
		if len(packed) > 0 {
			return packed
		}
	}
	return nil
}

func packUnits(eligible []Unit, seed Unit, target int, cfg MMRConfig) []Unit {
	if seed.Size > target {
		return nil
	}
	others := make([]Unit, 0, len(eligible))
	for _, u := range eligible {
		if sameUnit(u, seed) {
			continue
		}
		others = append(others, u)
	}
	sort.SliceStable(others, func(i, j int) bool {
		ci := matchCost(others[i].AvgRating-seed.AvgRating, others[i].AvgLatency-seed.AvgLatency, cfg)
		cj := matchCost(others[j].AvgRating-seed.AvgRating, others[j].AvgLatency-seed.AvgLatency, cfg)
		if ci != cj {
			return ci < cj
		}
		if others[i].JoinedAtMs != others[j].JoinedAtMs {
			return others[i].JoinedAtMs < others[j].JoinedAtMs
		}
		return others[i].AvgRating < others[j].AvgRating
	})

	need := target - seed.Size
	if need == 0 {
		return []Unit{seed}
	}

	chosen := make([]Unit, 0, len(others))
	var found []Unit
	var dfs func(i, left int)
	dfs = func(i, left int) {
		if found != nil {
			return
		}
		if left == 0 {
			found = append([]Unit{seed}, chosen...)
			return
		}
		if i >= len(others) {
			return
		}
		dfs(i+1, left)
		if found != nil {
			return
		}
		if others[i].Size <= left {
			chosen = append(chosen, others[i])
			dfs(i+1, left-others[i].Size)
			chosen = chosen[:len(chosen)-1]
		}
	}
	dfs(0, need)
	return found
}

func sameUnit(a, b Unit) bool {
	if a.PartyID != uuid.Nil || b.PartyID != uuid.Nil {
		return a.PartyID == b.PartyID && a.PartyID != uuid.Nil
	}
	if len(a.Members) == 0 || len(b.Members) == 0 {
		return false
	}
	return a.Members[0].PlayerID == b.Members[0].PlayerID
}

func FlattenUnits(units []Unit) []queue.Candidate {
	var out []queue.Candidate
	for _, u := range units {
		out = append(out, u.Members...)
	}
	return out
}

func HasParty(units []Unit) bool {
	for _, u := range units {
		if u.PartyID != uuid.Nil && u.Size > 1 {
			return true
		}
	}
	return false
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
			PlayerID:  c.PlayerID,
			Rating:    c.Rating,
			LatencyMs: c.LatencyMs,
			Team:      team,
			PartyID:   c.PartyID,
		})
	}
	return out
}

func AssignPartyTeams(units []Unit) []Assignment {
	ordered := append([]Unit(nil), units...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Size != ordered[j].Size {
			return ordered[i].Size > ordered[j].Size
		}
		if ordered[i].AvgRating != ordered[j].AvgRating {
			return ordered[i].AvgRating > ordered[j].AvgRating
		}
		return ordered[i].PartyID.String() < ordered[j].PartyID.String()
	})

	count := [3]int{}
	sum := [3]int{}
	var out []Assignment
	for _, u := range ordered {
		team := pickTeam(u.Size, count, sum)
		for _, m := range u.Members {
			out = append(out, Assignment{
				PlayerID:  m.PlayerID,
				Rating:    m.Rating,
				LatencyMs: m.LatencyMs,
				Team:      team,
				PartyID:   u.PartyID,
			})
			count[team]++
			sum[team] += m.Rating
		}
	}
	return out
}

func pickTeam(size int, count, sum [3]int) int {
	can1 := count[1]+size <= MaxPartySize
	can2 := count[2]+size <= MaxPartySize
	switch {
	case can1 && !can2:
		return 1
	case can2 && !can1:
		return 2
	case can1 && can2:
		if sum[1] < sum[2] {
			return 1
		}
		if sum[2] < sum[1] {
			return 2
		}
		if count[1] <= count[2] {
			return 1
		}
		return 2
	default:
		return 1
	}
}

func ComputeQuality(as []Assignment) Quality {
	if len(as) == 0 {
		return Quality{}
	}
	minR, maxR := as[0].Rating, as[0].Rating
	minL, maxL := as[0].LatencyMs, as[0].LatencyMs
	sum1, sum2, n1, n2 := 0, 0, 0, 0
	latSum := 0
	for _, a := range as {
		if a.Rating < minR {
			minR = a.Rating
		}
		if a.Rating > maxR {
			maxR = a.Rating
		}
		if a.LatencyMs < minL {
			minL = a.LatencyMs
		}
		if a.LatencyMs > maxL {
			maxL = a.LatencyMs
		}
		latSum += a.LatencyMs
		if a.Team == 1 {
			sum1 += a.Rating
			n1++
		} else {
			sum2 += a.Rating
			n2++
		}
	}
	spread := maxR - minR
	latSpread := maxL - minL
	avg1, avg2 := 0, 0
	if n1 > 0 {
		avg1 = sum1 / n1
	}
	if n2 > 0 {
		avg2 = sum2 / n2
	}
	delta := abs(avg1 - avg2)
	score := 1000 - spread - 2*delta - latSpread
	if score < 0 {
		score = 0
	}
	return Quality{
		Score:         score,
		RatingSpread:  spread,
		TeamDelta:     delta,
		Team1Avg:      avg1,
		Team2Avg:      avg2,
		AvgLatency:    latSum / len(as),
		LatencySpread: latSpread,
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
