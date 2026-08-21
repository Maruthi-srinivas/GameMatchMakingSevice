package match

import (
	"time"

	"github.com/google/uuid"
)

const StatusMatched = "MATCHED"

type Match struct {
	ID            uuid.UUID
	GameMode      string
	Region        string
	Status        string
	QualityScore  int
	RatingSpread  int
	TeamDelta     int
	AvgLatencyMs  int
	LatencySpread int
	CreatedAt     time.Time
	Players       []Player
}

type Player struct {
	PlayerID      uuid.UUID
	Username      string
	Team          int
	RatingAtMatch int
}
