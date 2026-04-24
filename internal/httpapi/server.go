package httpapi

import (
	"net/http"

	"github.com/bedrock/m-saude/internal/records"
	"github.com/bedrock/m-saude/internal/security"
)

type ServerConfig struct {
	Authenticator security.Authenticator
	Service       *records.Service
	MaxUploadSize int64
	RequireTLS    bool
}

type Server struct {
	authenticator security.Authenticator
	service       *records.Service
	maxUploadSize int64
	requireTLS    bool
}

func NewServer(cfg ServerConfig) *Server {
	return &Server{
		authenticator: cfg.Authenticator,
		service:       cfg.Service,
		maxUploadSize: cfg.MaxUploadSize,
		requireTLS:    cfg.RequireTLS,
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.Handle("POST /v1/exams/upload", s.withAuth(http.HandlerFunc(s.uploadExam)))
	mux.Handle("GET /v1/exams", s.withAuth(http.HandlerFunc(s.listExams)))
	mux.Handle("GET /v1/exams/{record_id}", s.withAuth(http.HandlerFunc(s.getExam)))
	mux.Handle("GET /v1/exams/{record_id}/image", s.withAuth(http.HandlerFunc(s.getExamImage)))
	mux.Handle("GET /v1/exams/{record_id}/shares", s.withAuth(http.HandlerFunc(s.listShares)))
	mux.Handle("POST /v1/exams/{record_id}/shares", s.withAuth(http.HandlerFunc(s.createShare)))
	mux.Handle("DELETE /v1/exams/{record_id}/shares/{share_id}", s.withAuth(http.HandlerFunc(s.revokeShare)))
	mux.Handle("GET /v1/fhir/DocumentReference/{record_id}", s.withAuth(http.HandlerFunc(s.getFHIRDocumentReference)))
	mux.HandleFunc("GET /v1/shares/{token}", s.getShare)
	mux.HandleFunc("GET /v1/shares/{token}/image", s.getShareImage)
	return s.securityHeaders(s.requireTLSMiddleware(mux))
}
