package matchmaking

import (
	"encoding/json"

	"github.com/google/uuid"

	"bematchservice/internal/match"
	"bematchservice/internal/notification"
	"bematchservice/internal/repository"
)

func outboxEvent(ev notification.Event) repository.OutboxEvent {
	if ev.EventID == "" {
		ev.EventID = uuid.NewString()
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return repository.OutboxEvent{}
	}
	id, _ := uuid.Parse(ev.EventID)
	if id == uuid.Nil {
		id = uuid.New()
		ev.EventID = id.String()
		payload, _ = json.Marshal(ev)
	}
	return repository.OutboxEvent{EventID: id, Type: ev.Type, Payload: payload}
}

func playerIDsFromMatch(m match.Match) []string {
	ids := make([]string, 0, len(m.Players))
	for _, p := range m.Players {
		ids = append(ids, p.PlayerID.String())
	}
	return ids
}

func playerUUIDsFromMatch(m match.Match) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(m.Players))
	for _, p := range m.Players {
		ids = append(ids, p.PlayerID)
	}
	return ids
}

func teamsFromMatch(m match.Match) []notification.Team {
	teams := map[int][]notification.TeamPlayer{1: {}, 2: {}}
	for _, p := range m.Players {
		teams[p.Team] = append(teams[p.Team], notification.TeamPlayer{
			PlayerID:      p.PlayerID.String(),
			Username:      p.Username,
			RatingAtMatch: p.RatingAtMatch,
		})
	}
	return []notification.Team{
		{Team: 1, Players: teams[1]},
		{Team: 2, Players: teams[2]},
	}
}

func matchFoundEvent(m match.Match) notification.Event {
	return notification.Event{
		EventID:       uuid.NewString(),
		Type:          notification.TypeMatchFound,
		MatchID:       m.ID.String(),
		GameMode:      m.GameMode,
		Region:        m.Region,
		PlayerIDs:     playerIDsFromMatch(m),
		AvgLatencyMs:  m.AvgLatencyMs,
		LatencySpread: m.LatencySpread,
		QualityScore:  m.QualityScore,
		Teams:         teamsFromMatch(m),
	}
}

func serverReadyEvent(m match.Match) notification.Event {
	return notification.Event{
		EventID:         uuid.NewString(),
		Type:            notification.TypeServerReady,
		MatchID:         m.ID.String(),
		GameMode:        m.GameMode,
		Region:          m.Region,
		PlayerIDs:       playerIDsFromMatch(m),
		ServerID:        m.ServerID,
		ServerHost:      m.ServerHost,
		ServerPort:      m.ServerPort,
		ConnectionToken: m.ConnectionToken,
		Teams:           teamsFromMatch(m),
	}
}

func cancelledEvent(m match.Match) notification.Event {
	return notification.Event{
		EventID:   uuid.NewString(),
		Type:      notification.TypeMatchCancelled,
		MatchID:   m.ID.String(),
		GameMode:  m.GameMode,
		Region:    m.Region,
		PlayerIDs: playerIDsFromMatch(m),
	}
}

func requeuedEvent(m match.Match) notification.Event {
	return notification.Event{
		EventID:   uuid.NewString(),
		Type:      notification.TypeRequeued,
		MatchID:   m.ID.String(),
		GameMode:  m.GameMode,
		Region:    m.Region,
		PlayerIDs: playerIDsFromMatch(m),
	}
}

func completedEvent(m match.Match) notification.Event {
	return notification.Event{
		EventID:    uuid.NewString(),
		Type:       notification.TypeMatchCompleted,
		MatchID:    m.ID.String(),
		GameMode:   m.GameMode,
		Region:     m.Region,
		PlayerIDs:  playerIDsFromMatch(m),
		WinnerTeam: m.WinnerTeam,
		Teams:      teamsFromMatch(m),
	}
}

func pickWinner(m match.Match) int {
	sum := map[int]int{}
	n := map[int]int{}
	for _, p := range m.Players {
		sum[p.Team] += p.RatingAtMatch
		n[p.Team]++
	}
	avg := func(team int) int {
		if n[team] == 0 {
			return 0
		}
		return sum[team] / n[team]
	}
	if avg(2) > avg(1) {
		return 2
	}
	return 1
}

func ClampRating(v int) int {
	if v < 0 {
		return 0
	}
	if v > 3000 {
		return 3000
	}
	return v
}

func ApplyDelta(rating, delta int, winner bool) int {
	if winner {
		return ClampRating(rating + delta)
	}
	return ClampRating(rating - delta)
}
