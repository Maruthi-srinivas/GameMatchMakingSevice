package match

import (
	"time"

	"github.com/google/uuid"
)

const (
	StatusMatched          = "MATCHED"
	StatusServerAllocating = "SERVER_ALLOCATING"
	StatusReady            = "READY"
	StatusInGame           = "IN_GAME"
	StatusCompleted        = "COMPLETED"
	StatusCancelled        = "CANCELLED"
)

const (
	ServerAvailable  = "AVAILABLE"
	ServerAllocating = "ALLOCATING"
	ServerActive     = "ACTIVE"
	ServerDraining   = "DRAINING"
)

type Match struct {
	ID               uuid.UUID
	GameMode         string
	Region           string
	Status           string
	QualityScore     int
	RatingSpread     int
	TeamDelta        int
	AvgLatencyMs     int
	LatencySpread    int
	ServerID         string
	ServerHost       string
	ServerPort       int
	ConnectionToken  string
	AcceptDeadlineAt *time.Time
	StartedAt        *time.Time
	CompletedAt      *time.Time
	WinnerTeam       int
	CreatedAt        time.Time
	Players          []Player
	RatingChanges    []RatingChange
}

type Player struct {
	PlayerID      uuid.UUID
	Username      string
	Team          int
	RatingAtMatch int
	Accepted      bool
	AcceptedAt    *time.Time
}

type RatingChange struct {
	PlayerID     uuid.UUID
	RatingBefore int
	RatingAfter  int
}

type Assignment struct {
	ServerID string
	Host     string
	Port     int
	Token    string
}

type Server struct {
	ID      string
	Host    string
	Port    int
	Status  string
	MatchID uuid.UUID
	Region  string
}
