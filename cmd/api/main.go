package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/bedrock/m-saude/internal/audit"
	"github.com/bedrock/m-saude/internal/config"
	"github.com/bedrock/m-saude/internal/consent"
	"github.com/bedrock/m-saude/internal/httpapi"
	"github.com/bedrock/m-saude/internal/ocr"
	"github.com/bedrock/m-saude/internal/records"
	"github.com/bedrock/m-saude/internal/security"
	"github.com/bedrock/m-saude/internal/storage"
)

func main() {
	logger := log.New(os.Stdout, "m-saude-api ", log.LstdFlags|log.LUTC)

	cfg, err := config.Load()
	if err != nil {
		logger.Fatalf("configuration error: %v", err)
	}
	if cfg.InsecureDevKey {
		logger.Print("WARNING: using the insecure development encryption key; set M_SAUDE_MASTER_KEY_BASE64 before storing real health data")
	}

	sealer, err := security.NewSealer(cfg.MasterKey)
	if err != nil {
		logger.Fatalf("encryption setup failed: %v", err)
	}

	objectStore := storage.NewEncryptedFileStore(filepath.Join(cfg.DataDir, "objects"), sealer)
	repository := records.NewEncryptedFileRepository(filepath.Join(cfg.DataDir, "metadata", "state.enc"), sealer)
	auditSink := audit.NewEncryptedJSONLSink(filepath.Join(cfg.DataDir, "audit", "audit.encjsonl"), sealer)
	consentLedger := consent.NoopLedger{}
	ocrEngine := ocr.NewTesseract(cfg.OCRTesseractPath, cfg.OCRTimeout)
	authenticator := security.NewStaticTokenAuthenticator(cfg.DevTokens)

	service := records.NewService(records.ServiceDeps{
		Store:          objectStore,
		Repository:     repository,
		Audit:          auditSink,
		ConsentLedger:  consentLedger,
		OCR:            ocrEngine,
		MaxUploadBytes: cfg.MaxUploadBytes,
		AllowedMIMEs:   cfg.AllowedMIMEs,
		MaxShareTTL:    cfg.MaxShareTTL,
		PublicBaseURL:  cfg.PublicBaseURL,
	})

	api := httpapi.NewServer(httpapi.ServerConfig{
		Authenticator: authenticator,
		Service:       service,
		MaxUploadSize: cfg.MaxUploadBytes,
		RequireTLS:    cfg.RequireTLS,
	})

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Printf("listening on %s", cfg.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatalf("server failed: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		logger.Printf("graceful shutdown failed: %v", err)
	}
}
