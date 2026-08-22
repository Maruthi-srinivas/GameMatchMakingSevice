package notification

const (
	TypeQueueJoined  = "QUEUE_JOINED"
	TypeQueueUpdated = "QUEUE_UPDATED"
	TypeMatchFound   = "MATCH_FOUND"
)

const Channel = "matchmaking:events"

type TeamPlayer struct {
	PlayerID      string `json:"player_id"`
	Username      string `json:"username"`
	RatingAtMatch int    `json:"rating_at_match"`
}

type Team struct {
	Team    int          `json:"team"`
	Players []TeamPlayer `json:"players"`
}

type Event struct {
	Type          string   `json:"type"`
	PlayerID      string   `json:"player_id,omitempty"`
	PlayerIDs     []string `json:"player_ids,omitempty"`
	MatchID       string   `json:"match_id,omitempty"`
	GameMode      string   `json:"game_mode,omitempty"`
	Region        string   `json:"region,omitempty"`
	QueueSize     int64    `json:"queue_size,omitempty"`
	Position      int64    `json:"position,omitempty"`
	PartyID       string   `json:"party_id,omitempty"`
	QualityScore  int      `json:"quality_score,omitempty"`
	AvgLatencyMs  int      `json:"avg_latency_ms,omitempty"`
	LatencySpread int      `json:"latency_spread,omitempty"`
	Teams         []Team   `json:"teams,omitempty"`
}

func (e Event) Recipients() []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	add(e.PlayerID)
	for _, id := range e.PlayerIDs {
		add(id)
	}
	return out
}
