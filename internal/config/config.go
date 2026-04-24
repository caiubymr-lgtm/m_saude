package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bedrock/m-saude/internal/security"
)

const devKeyBase64 = "ZGV2LW9ubHktbS1zYXVkZS1rZXktMzItYnl0ZXMhISE="

type Config struct {
	Addr              string
	DataDir           string
	MasterKey         []byte
	InsecureDevKey    bool
	MaxUploadBytes    int64
	AllowedMIMEs      map[string]struct{}
	MaxShareTTL       time.Duration
	OCRTimeout        time.Duration
	OCRTesseractPath  string
	RequireTLS        bool
	PublicBaseURL     string
	DevTokens         map[string]security.Principal
}

func Load() (Config, error) {
	cfg := Config{
		Addr:             getenv("M_SAUDE_ADDR", ":8080"),
		DataDir:          getenv("M_SAUDE_DATA_DIR", "./data"),
		MaxUploadBytes:   getenvInt64("M_SAUDE_MAX_UPLOAD_BYTES", 15<<20),
		AllowedMIMEs:     parseMIMEs(getenv("M_SAUDE_ALLOWED_MIMES", "image/jpeg,image/png,image/tiff,image/webp,application/pdf")),
		MaxShareTTL:      getenvDuration("M_SAUDE_MAX_SHARE_TTL", 72*time.Hour),
		OCRTimeout:       getenvDuration("M_SAUDE_OCR_TIMEOUT", 30*time.Second),
		OCRTesseractPath: os.Getenv("M_SAUDE_TESSERACT_PATH"),
		RequireTLS:       getenvBool("M_SAUDE_REQUIRE_TLS", false),
		PublicBaseURL:    strings.TrimRight(getenv("M_SAUDE_PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		DevTokens:        security.ParseStaticTokens(getenv("M_SAUDE_DEV_TOKENS", "patient-dev-token:patient-demo:patient:patient-demo,doctor-dev-token:doctor-demo:doctor:,hospital-dev-token:hospital-demo:hospital:")),
	}

	keyText := os.Getenv("M_SAUDE_MASTER_KEY_BASE64")
	if keyText == "" {
		if !getenvBool("M_SAUDE_ALLOW_INSECURE_DEV_KEY", false) {
			return Config{}, errors.New("M_SAUDE_MASTER_KEY_BASE64 is required; for local-only development set M_SAUDE_ALLOW_INSECURE_DEV_KEY=true")
		}
		keyText = devKeyBase64
		cfg.InsecureDevKey = true
	}

	key, err := base64.StdEncoding.DecodeString(keyText)
	if err != nil {
		return Config{}, fmt.Errorf("decode M_SAUDE_MASTER_KEY_BASE64: %w", err)
	}
	if len(key) != 32 {
		return Config{}, fmt.Errorf("M_SAUDE_MASTER_KEY_BASE64 must decode to 32 bytes for AES-256-GCM, got %d", len(key))
	}
	cfg.MasterKey = key

	if len(cfg.AllowedMIMEs) == 0 {
		return Config{}, errors.New("at least one allowed MIME type is required")
	}
	return cfg, nil
}

func getenv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func getenvBool(name string, fallback bool) bool {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvInt64(name string, fallback int64) int64 {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func getenvDuration(name string, fallback time.Duration) time.Duration {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func parseMIMEs(raw string) map[string]struct{} {
	mimes := map[string]struct{}{}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(strings.ToLower(item))
		if item != "" {
			mimes[item] = struct{}{}
		}
	}
	return mimes
}
