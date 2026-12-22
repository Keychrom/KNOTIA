package model

import (
	"encoding/json"
	"time"
)

// DeliveryRetry is a persisted KNP delivery retry job. It survives restarts so
// pending retries are not lost when the process stops.
type DeliveryRetry struct {
	DeliveryID    string          `json:"delivery_id"`
	Domain        string          `json:"domain"`
	Activity      json.RawMessage `json:"activity"`
	Attempts      int             `json:"attempts"`
	NextAttemptAt time.Time       `json:"next_attempt_at"`
}
