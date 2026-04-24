package consent

import (
	"context"
	"time"
)

type Event struct {
	ID        string
	At        time.Time
	Action    string
	PatientID string
	RecordID  string
	ShareID   string
	ActorID   string
	Scope     string
}

type Ledger interface {
	Append(ctx context.Context, event Event) error
}

// NoopLedger keeps the consent API boundary in the application layer.
// Production deployments can replace it with QLDB, a managed ledger, or
// another immutable consent log without changing request handlers.
type NoopLedger struct{}

func (NoopLedger) Append(context.Context, Event) error {
	return nil
}
