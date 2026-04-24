package security

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

const envelopeMagic = "MSAUDE1"

type Sealer struct {
	aead cipher.AEAD
}

func NewSealer(key []byte) (*Sealer, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("AES-256-GCM requires a 32-byte key, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

func (s *Sealer) Seal(plaintext, aad []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ciphertext := s.aead.Seal(nil, nonce, plaintext, aad)
	out := make([]byte, 0, len(envelopeMagic)+len(nonce)+len(ciphertext))
	out = append(out, []byte(envelopeMagic)...)
	out = append(out, nonce...)
	out = append(out, ciphertext...)
	return out, nil
}

func (s *Sealer) Open(envelope, aad []byte) ([]byte, error) {
	if !bytes.HasPrefix(envelope, []byte(envelopeMagic)) {
		return nil, errors.New("unsupported encrypted envelope")
	}
	envelope = envelope[len(envelopeMagic):]
	if len(envelope) < s.aead.NonceSize() {
		return nil, errors.New("truncated encrypted envelope")
	}
	nonce := envelope[:s.aead.NonceSize()]
	ciphertext := envelope[s.aead.NonceSize():]
	return s.aead.Open(nil, nonce, ciphertext, aad)
}

func NewID(prefix string) (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return prefix + "_" + base64.RawURLEncoding.EncodeToString(random), nil
}

func NewSecretToken(prefix string) (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return prefix + "_" + base64.RawURLEncoding.EncodeToString(random), nil
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
