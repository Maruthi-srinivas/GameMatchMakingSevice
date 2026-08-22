package party

import (
	"time"

	"github.com/google/uuid"
)

const (
	StatusOpen      = "OPEN"
	StatusQueued    = "QUEUED"
	StatusMatched   = "MATCHED"
	StatusDisbanded = "DISBANDED"
)

type Member struct {
	PlayerID  uuid.UUID
	Username  string
	Rating    int
	LatencyMs int
}

type Party struct {
	ID        uuid.UUID
	LeaderID  uuid.UUID
	Status    string
	CreatedAt time.Time
	Members   []Member
}

func (p Party) Size() int {
	return len(p.Members)
}

func (p Party) MemberIDs() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(p.Members))
	for _, m := range p.Members {
		ids = append(ids, m.PlayerID)
	}
	return ids
}

func (p Party) IsLeader(playerID uuid.UUID) bool {
	return p.LeaderID == playerID
}

func (p Party) Contains(playerID uuid.UUID) bool {
	for _, m := range p.Members {
		if m.PlayerID == playerID {
			return true
		}
	}
	return false
}
