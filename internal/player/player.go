package player

import (
	"time"

	"github.com/google/uuid"
)

type Player struct {
	ID        uuid.UUID
	Username  string
	Rating    int
	Region    string
	LatencyMs int
	CreatedAt time.Time
}
