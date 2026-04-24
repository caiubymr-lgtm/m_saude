package storage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/bedrock/m-saude/internal/security"
)

type EncryptedFileStore struct {
	root   string
	sealer *security.Sealer
}

type objectMetadata struct {
	ContentType string            `json:"content_type"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

func NewEncryptedFileStore(root string, sealer *security.Sealer) *EncryptedFileStore {
	return &EncryptedFileStore{root: root, sealer: sealer}
}

func (s *EncryptedFileStore) Put(_ context.Context, input PutObjectInput) error {
	if input.Key == "" {
		return errors.New("object key is required")
	}

	bodyPath, err := s.pathFor(input.Key, ".bin.enc")
	if err != nil {
		return err
	}
	metaPath, err := s.pathFor(input.Key, ".meta.enc")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(bodyPath), 0o700); err != nil {
		return err
	}

	sealedBody, err := s.sealer.Seal(input.Content, []byte("object:"+input.Key))
	if err != nil {
		return err
	}
	if err := writeFileAtomic(bodyPath, sealedBody, 0o600); err != nil {
		return err
	}

	metaPayload, err := json.Marshal(objectMetadata{
		ContentType: input.ContentType,
		Metadata:    input.Metadata,
	})
	if err != nil {
		return err
	}
	sealedMeta, err := s.sealer.Seal(metaPayload, []byte("object-meta:"+input.Key))
	if err != nil {
		return err
	}
	return writeFileAtomic(metaPath, sealedMeta, 0o600)
}

func (s *EncryptedFileStore) Get(_ context.Context, key string) (Object, error) {
	bodyPath, err := s.pathFor(key, ".bin.enc")
	if err != nil {
		return Object{}, err
	}
	metaPath, err := s.pathFor(key, ".meta.enc")
	if err != nil {
		return Object{}, err
	}

	sealedBody, err := os.ReadFile(bodyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return Object{}, ErrNotFound
		}
		return Object{}, err
	}
	body, err := s.sealer.Open(sealedBody, []byte("object:"+key))
	if err != nil {
		return Object{}, err
	}

	sealedMeta, err := os.ReadFile(metaPath)
	if err != nil {
		return Object{}, err
	}
	metaPayload, err := s.sealer.Open(sealedMeta, []byte("object-meta:"+key))
	if err != nil {
		return Object{}, err
	}
	var meta objectMetadata
	if err := json.Unmarshal(metaPayload, &meta); err != nil {
		return Object{}, err
	}

	return Object{
		Content:     body,
		ContentType: meta.ContentType,
		Metadata:    meta.Metadata,
	}, nil
}

func (s *EncryptedFileStore) pathFor(key, suffix string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" || strings.Contains(key, "\\") {
		return "", errors.New("invalid object key")
	}
	clean := filepath.Clean(filepath.FromSlash(key))
	if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return "", errors.New("invalid object key")
	}
	return filepath.Join(s.root, clean+suffix), nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if retryErr := os.Rename(tmp, path); retryErr != nil {
			_ = os.Remove(tmp)
			return retryErr
		}
	}
	return nil
}

var ErrNotFound = errors.New("object not found")
