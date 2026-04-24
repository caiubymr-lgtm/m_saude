package records

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/bedrock/m-saude/internal/security"
)

type Repository interface {
	SaveRecord(ctx context.Context, record Record) error
	GetRecord(ctx context.Context, id string) (Record, error)
	ListRecordsByPatient(ctx context.Context, patientID string) ([]Record, error)
	SaveShare(ctx context.Context, share Share) error
	GetShare(ctx context.Context, id string) (Share, error)
	ListSharesByRecord(ctx context.Context, recordID string) ([]Share, error)
	GetShareByTokenHash(ctx context.Context, tokenHash string) (Share, error)
}

type EncryptedFileRepository struct {
	path   string
	sealer *security.Sealer
	mu     sync.Mutex
}

type repositoryState struct {
	Records map[string]Record `json:"records"`
	Shares  map[string]Share  `json:"shares"`
}

func NewEncryptedFileRepository(path string, sealer *security.Sealer) *EncryptedFileRepository {
	return &EncryptedFileRepository{path: path, sealer: sealer}
}

func (r *EncryptedFileRepository) SaveRecord(_ context.Context, record Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, err := r.load()
	if err != nil {
		return err
	}
	state.Records[record.ID] = record
	return r.save(state)
}

func (r *EncryptedFileRepository) GetRecord(_ context.Context, id string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, err := r.load()
	if err != nil {
		return Record{}, err
	}
	record, ok := state.Records[id]
	if !ok {
		return Record{}, ErrNotFound
	}
	return record, nil
}

func (r *EncryptedFileRepository) ListRecordsByPatient(_ context.Context, patientID string) ([]Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, err := r.load()
	if err != nil {
		return nil, err
	}
	records := make([]Record, 0)
	for _, record := range state.Records {
		if record.PatientID == patientID {
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].UploadedAt.After(records[j].UploadedAt)
	})
	return records, nil
}

func (r *EncryptedFileRepository) SaveShare(_ context.Context, share Share) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, err := r.load()
	if err != nil {
		return err
	}
	state.Shares[share.ID] = share
	return r.save(state)
}

func (r *EncryptedFileRepository) GetShare(_ context.Context, id string) (Share, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, err := r.load()
	if err != nil {
		return Share{}, err
	}
	share, ok := state.Shares[id]
	if !ok {
		return Share{}, ErrNotFound
	}
	return share, nil
}

func (r *EncryptedFileRepository) ListSharesByRecord(_ context.Context, recordID string) ([]Share, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, err := r.load()
	if err != nil {
		return nil, err
	}
	shares := make([]Share, 0)
	for _, share := range state.Shares {
		if share.RecordID == recordID {
			shares = append(shares, share)
		}
	}
	sort.Slice(shares, func(i, j int) bool {
		return shares[i].CreatedAt.After(shares[j].CreatedAt)
	})
	return shares, nil
}

func (r *EncryptedFileRepository) GetShareByTokenHash(_ context.Context, tokenHash string) (Share, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, err := r.load()
	if err != nil {
		return Share{}, err
	}
	for _, share := range state.Shares {
		if share.TokenHash == tokenHash {
			return share, nil
		}
	}
	return Share{}, ErrNotFound
}

func (r *EncryptedFileRepository) load() (repositoryState, error) {
	state := repositoryState{
		Records: map[string]Record{},
		Shares:  map[string]Share{},
	}
	sealed, err := os.ReadFile(r.path)
	if err != nil {
		if os.IsNotExist(err) {
			return state, nil
		}
		return state, err
	}
	payload, err := r.sealer.Open(sealed, []byte("repository-state-v1"))
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(payload, &state); err != nil {
		return state, err
	}
	if state.Records == nil {
		state.Records = map[string]Record{}
	}
	if state.Shares == nil {
		state.Shares = map[string]Share{}
	}
	return state, nil
}

func (r *EncryptedFileRepository) save(state repositoryState) error {
	payload, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	sealed, err := r.sealer.Seal(payload, []byte("repository-state-v1"))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, r.path); err != nil {
		_ = os.Remove(r.path)
		if retryErr := os.Rename(tmp, r.path); retryErr != nil {
			_ = os.Remove(tmp)
			return retryErr
		}
	}
	return nil
}
