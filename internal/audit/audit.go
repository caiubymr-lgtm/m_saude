package audit

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/bedrock/m-saude/internal/security"
)

type Event struct {
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	Action    string    `json:"action"`
	Outcome   string    `json:"outcome"`
	ActorID   string    `json:"actor_id,omitempty"`
	Role      string    `json:"role,omitempty"`
	PatientID string    `json:"patient_id,omitempty"`
	RecordID  string    `json:"record_id,omitempty"`
	ShareID   string    `json:"share_id,omitempty"`
	IP        string    `json:"ip,omitempty"`
	UserAgent string    `json:"user_agent,omitempty"`
	Reason    string    `json:"reason,omitempty"`
}

type Sink interface {
	Record(ctx context.Context, event Event) error
}

type RequestInfo struct {
	IP        string
	UserAgent string
}

type EncryptedJSONLSink struct {
	path   string
	sealer *security.Sealer
	mu     sync.Mutex
}

func NewEncryptedJSONLSink(path string, sealer *security.Sealer) *EncryptedJSONLSink {
	return &EncryptedJSONLSink{path: path, sealer: sealer}
}

func (s *EncryptedJSONLSink) Record(_ context.Context, event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if event.ID == "" {
		id, err := security.NewID("aud")
		if err != nil {
			return err
		}
		event.ID = id
	}
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}

	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	sealed, err := s.sealer.Seal(payload, []byte("audit-event-v1"))
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()

	line := base64.StdEncoding.EncodeToString(sealed) + "\n"
	_, err = file.WriteString(line)
	return err
}
