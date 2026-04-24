package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bedrock/m-saude/internal/audit"
	"github.com/bedrock/m-saude/internal/fhir"
	"github.com/bedrock/m-saude/internal/records"
	"github.com/bedrock/m-saude/internal/security"
)

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) uploadExam(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing principal")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.maxUploadSize)
	if err := r.ParseMultipartForm(s.maxUploadSize); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file field is required")
		return
	}
	defer file.Close()

	content, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read upload")
		return
	}
	contentType := strings.TrimSpace(header.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = http.DetectContentType(content)
	}
	occurredAt, err := parseOptionalTime(r.FormValue("occurred_at"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "occurred_at must be RFC3339 or YYYY-MM-DD")
		return
	}

	record, err := s.service.UploadExam(r.Context(), principal, records.UploadInput{
		FileName:    header.Filename,
		ContentType: contentType,
		Content:     content,
		ExamType:    r.FormValue("exam_type"),
		OccurredAt:  occurredAt,
	}, s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	respondJSON(w, http.StatusCreated, record)
}

func (s *Server) listExams(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing principal")
		return
	}
	items, err := s.service.ListRecords(r.Context(), principal, s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) getExam(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing principal")
		return
	}
	record, err := s.service.GetRecord(r.Context(), principal, r.PathValue("record_id"), s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, record)
}

func (s *Server) getExamImage(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing principal")
		return
	}
	record, object, err := s.service.GetRecordImage(r.Context(), principal, r.PathValue("record_id"), s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeObject(w, record.FileName, object.ContentType, object.Content)
}

func (s *Server) createShare(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing principal")
		return
	}
	var input records.CreateShareInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid share request")
		return
	}
	result, err := s.service.CreateShare(r.Context(), principal, r.PathValue("record_id"), input, s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	respondJSON(w, http.StatusCreated, result)
}

func (s *Server) listShares(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing principal")
		return
	}
	shares, err := s.service.ListShares(r.Context(), principal, r.PathValue("record_id"), s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"items": shares})
}

func (s *Server) revokeShare(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing principal")
		return
	}
	share, err := s.service.RevokeShare(r.Context(), principal, r.PathValue("record_id"), r.PathValue("share_id"), s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, share)
}

func (s *Server) getShare(w http.ResponseWriter, r *http.Request) {
	viewer, err := s.optionalPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid bearer token")
		return
	}
	view, err := s.service.GetSharedRecord(r.Context(), r.PathValue("token"), viewer, s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, view)
}

func (s *Server) getShareImage(w http.ResponseWriter, r *http.Request) {
	viewer, err := s.optionalPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid bearer token")
		return
	}
	record, object, err := s.service.GetSharedImage(r.Context(), r.PathValue("token"), viewer, s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeObject(w, record.FileName, object.ContentType, object.Content)
}

func (s *Server) getFHIRDocumentReference(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing principal")
		return
	}
	record, err := s.service.GetRecord(r.Context(), principal, r.PathValue("record_id"), s.auditInfo(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, fhir.DocumentReference(record, baseURLFromRequest(r)))
}

func (s *Server) auditInfo(r *http.Request) audit.RequestInfo {
	return audit.RequestInfo{
		IP:        requestIP(r),
		UserAgent: r.UserAgent(),
	}
}

func parseOptionalTime(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return &parsed, nil
	}
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func respondJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	respondJSON(w, status, map[string]string{"error": message})
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, records.ErrBadRequest):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, records.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, records.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, records.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	default:
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func writeObject(w http.ResponseWriter, fileName string, contentType string, content []byte) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	if fileName != "" {
		w.Header().Set("Content-Disposition", `inline; filename="`+strings.ReplaceAll(fileName, `"`, "")+`"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func baseURLFromRequest(r *http.Request) string {
	proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if proto == "" {
		if r.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	return proto + "://" + host
}

func (s *Server) optionalPrincipal(r *http.Request) (*security.Principal, error) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return nil, nil
	}
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return nil, security.ErrInvalidToken
	}
	principal, err := s.authenticator.Authenticate(r.Context(), strings.TrimSpace(strings.TrimPrefix(header, prefix)))
	if err != nil {
		return nil, err
	}
	return &principal, nil
}
