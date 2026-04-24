package records

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/bedrock/m-saude/internal/audit"
	"github.com/bedrock/m-saude/internal/consent"
	"github.com/bedrock/m-saude/internal/ocr"
	"github.com/bedrock/m-saude/internal/security"
	"github.com/bedrock/m-saude/internal/storage"
)

type ServiceDeps struct {
	Store          storage.Store
	Repository     Repository
	Audit          audit.Sink
	ConsentLedger  consent.Ledger
	OCR            ocr.Engine
	MaxUploadBytes int64
	AllowedMIMEs   map[string]struct{}
	MaxShareTTL    time.Duration
	PublicBaseURL  string
}

type Service struct {
	store          storage.Store
	repository     Repository
	audit          audit.Sink
	consentLedger  consent.Ledger
	ocr            ocr.Engine
	maxUploadBytes int64
	allowedMIMEs   map[string]struct{}
	maxShareTTL    time.Duration
	publicBaseURL  string
}

func NewService(deps ServiceDeps) *Service {
	return &Service{
		store:          deps.Store,
		repository:     deps.Repository,
		audit:          deps.Audit,
		consentLedger:  deps.ConsentLedger,
		ocr:            deps.OCR,
		maxUploadBytes: deps.MaxUploadBytes,
		allowedMIMEs:   deps.AllowedMIMEs,
		maxShareTTL:    deps.MaxShareTTL,
		publicBaseURL:  strings.TrimRight(deps.PublicBaseURL, "/"),
	}
}

func (s *Service) UploadExam(ctx context.Context, principal security.Principal, input UploadInput, info audit.RequestInfo) (Record, error) {
	if principal.Role != security.RolePatient && principal.Role != security.RoleAdmin {
		s.recordAudit(ctx, principal, audit.Event{Action: "exam.upload", Outcome: "denied", Reason: "role not allowed", IP: info.IP, UserAgent: info.UserAgent})
		return Record{}, ErrForbidden
	}
	patientID := principal.PatientID
	if principal.Role == security.RoleAdmin && patientID == "" {
		patientID = principal.Subject
	}
	if patientID == "" {
		return Record{}, fmt.Errorf("%w: patient identity is required", ErrBadRequest)
	}
	if len(input.Content) == 0 {
		return Record{}, fmt.Errorf("%w: empty file", ErrBadRequest)
	}
	if s.maxUploadBytes > 0 && int64(len(input.Content)) > s.maxUploadBytes {
		return Record{}, fmt.Errorf("%w: file exceeds max upload size", ErrBadRequest)
	}
	contentType := canonicalMIME(input.ContentType)
	if _, ok := s.allowedMIMEs[contentType]; !ok {
		return Record{}, fmt.Errorf("%w: unsupported content type %q", ErrBadRequest, contentType)
	}

	ocrResult := s.ocr.Extract(ctx, input.Content, contentType)
	recordID, err := security.NewID("rec")
	if err != nil {
		return Record{}, err
	}
	sum := sha256.Sum256(input.Content)
	objectKey := fmt.Sprintf("patients/%s/records/%s/original", safePathPart(patientID), recordID)

	record := Record{
		ID:          recordID,
		PatientID:   patientID,
		ObjectKey:   objectKey,
		FileName:    sanitizeFileName(input.FileName),
		ContentType: contentType,
		SizeBytes:   int64(len(input.Content)),
		SHA256:      hex.EncodeToString(sum[:]),
		ExamType:    strings.TrimSpace(input.ExamType),
		OccurredAt:  input.OccurredAt,
		UploadedAt:  time.Now().UTC(),
		CreatedBy:   principal.Subject,
		OCR: OCRResult{
			Text:           ocrResult.Text,
			Status:         ocrResult.Status,
			Engine:         ocrResult.Engine,
			Error:          ocrResult.Error,
			DurationMillis: ocrResult.DurationMillis,
		},
	}

	if err := s.store.Put(ctx, storage.PutObjectInput{
		Key:         objectKey,
		Content:     input.Content,
		ContentType: contentType,
		Metadata: map[string]string{
			"record_id": record.ID,
			"sha256":    record.SHA256,
		},
	}); err != nil {
		return Record{}, err
	}
	if err := s.repository.SaveRecord(ctx, record); err != nil {
		return Record{}, err
	}

	s.recordAudit(ctx, principal, audit.Event{Action: "exam.upload", Outcome: "allowed", PatientID: patientID, RecordID: record.ID, IP: info.IP, UserAgent: info.UserAgent})
	return record, nil
}

func (s *Service) ListRecords(ctx context.Context, principal security.Principal, info audit.RequestInfo) ([]Record, error) {
	if principal.Role != security.RolePatient && principal.Role != security.RoleAdmin {
		s.recordAudit(ctx, principal, audit.Event{Action: "exam.list", Outcome: "denied", Reason: "role not allowed", IP: info.IP, UserAgent: info.UserAgent})
		return nil, ErrForbidden
	}
	patientID := principal.PatientID
	if patientID == "" {
		patientID = principal.Subject
	}
	records, err := s.repository.ListRecordsByPatient(ctx, patientID)
	if err == nil {
		s.recordAudit(ctx, principal, audit.Event{Action: "exam.list", Outcome: "allowed", PatientID: patientID, IP: info.IP, UserAgent: info.UserAgent})
	}
	return records, err
}

func (s *Service) GetRecord(ctx context.Context, principal security.Principal, recordID string, info audit.RequestInfo) (Record, error) {
	record, err := s.repository.GetRecord(ctx, recordID)
	if err != nil {
		return Record{}, err
	}
	if !canAccessPatientRecord(principal, record.PatientID) {
		s.recordAudit(ctx, principal, audit.Event{Action: "exam.view", Outcome: "denied", PatientID: record.PatientID, RecordID: record.ID, IP: info.IP, UserAgent: info.UserAgent})
		return Record{}, ErrForbidden
	}
	s.recordAudit(ctx, principal, audit.Event{Action: "exam.view", Outcome: "allowed", PatientID: record.PatientID, RecordID: record.ID, IP: info.IP, UserAgent: info.UserAgent})
	return record, nil
}

func (s *Service) GetRecordImage(ctx context.Context, principal security.Principal, recordID string, info audit.RequestInfo) (Record, storage.Object, error) {
	record, err := s.GetRecord(ctx, principal, recordID, info)
	if err != nil {
		return Record{}, storage.Object{}, err
	}
	object, err := s.store.Get(ctx, record.ObjectKey)
	if err != nil {
		return Record{}, storage.Object{}, err
	}
	s.recordAudit(ctx, principal, audit.Event{Action: "exam.image.download", Outcome: "allowed", PatientID: record.PatientID, RecordID: record.ID, IP: info.IP, UserAgent: info.UserAgent})
	return record, object, nil
}

func (s *Service) CreateShare(ctx context.Context, principal security.Principal, recordID string, input CreateShareInput, info audit.RequestInfo) (CreateShareResult, error) {
	if principal.Role != security.RolePatient {
		s.recordAudit(ctx, principal, audit.Event{Action: "share.create", Outcome: "denied", RecordID: recordID, Reason: "only patients can create shares", IP: info.IP, UserAgent: info.UserAgent})
		return CreateShareResult{}, ErrForbidden
	}
	record, err := s.repository.GetRecord(ctx, recordID)
	if err != nil {
		return CreateShareResult{}, err
	}
	if record.PatientID != principal.PatientID {
		s.recordAudit(ctx, principal, audit.Event{Action: "share.create", Outcome: "denied", PatientID: record.PatientID, RecordID: record.ID, Reason: "patient mismatch", IP: info.IP, UserAgent: info.UserAgent})
		return CreateShareResult{}, ErrForbidden
	}
	scope := input.Scope
	if scope == "" {
		scope = ShareScopePartial
	}
	if scope != ShareScopeTotal && scope != ShareScopePartial {
		return CreateShareResult{}, fmt.Errorf("%w: scope must be total or partial", ErrBadRequest)
	}
	ttl := time.Duration(input.ExpiresInMinutes) * time.Minute
	if ttl <= 0 {
		return CreateShareResult{}, fmt.Errorf("%w: expires_in_minutes must be positive", ErrBadRequest)
	}
	if s.maxShareTTL > 0 && ttl > s.maxShareTTL {
		return CreateShareResult{}, fmt.Errorf("%w: expires_in_minutes exceeds maximum", ErrBadRequest)
	}

	allowedFields := normalizeAllowedFields(scope, input.AllowedFields)
	token, err := security.NewSecretToken("shr")
	if err != nil {
		return CreateShareResult{}, err
	}
	shareID, err := security.NewID("shr")
	if err != nil {
		return CreateShareResult{}, err
	}
	share := Share{
		ID:            shareID,
		TokenHash:     security.HashToken(token),
		RecordID:      record.ID,
		PatientID:     record.PatientID,
		CreatedBy:     principal.Subject,
		GranteeID:     strings.TrimSpace(input.GranteeID),
		Scope:         scope,
		AllowedFields: allowedFields,
		CreatedAt:     time.Now().UTC(),
		ExpiresAt:     time.Now().UTC().Add(ttl),
	}
	if err := s.repository.SaveShare(ctx, share); err != nil {
		return CreateShareResult{}, err
	}
	_ = s.consentLedger.Append(ctx, consent.Event{
		ID:        share.ID,
		At:        share.CreatedAt,
		Action:    "share.create",
		PatientID: share.PatientID,
		RecordID:  share.RecordID,
		ShareID:   share.ID,
		ActorID:   principal.Subject,
		Scope:     string(share.Scope),
	})
	s.recordAudit(ctx, principal, audit.Event{Action: "share.create", Outcome: "allowed", PatientID: record.PatientID, RecordID: record.ID, ShareID: share.ID, IP: info.IP, UserAgent: info.UserAgent})

	return CreateShareResult{
		Share: share,
		Token: token,
		URL:   s.publicBaseURL + "/v1/shares/" + token,
	}, nil
}

func (s *Service) ListShares(ctx context.Context, principal security.Principal, recordID string, info audit.RequestInfo) ([]Share, error) {
	if principal.Role != security.RolePatient {
		s.recordAudit(ctx, principal, audit.Event{Action: "share.list", Outcome: "denied", RecordID: recordID, Reason: "only patients can list shares", IP: info.IP, UserAgent: info.UserAgent})
		return nil, ErrForbidden
	}
	record, err := s.repository.GetRecord(ctx, recordID)
	if err != nil {
		return nil, err
	}
	if record.PatientID != principal.PatientID {
		s.recordAudit(ctx, principal, audit.Event{Action: "share.list", Outcome: "denied", PatientID: record.PatientID, RecordID: record.ID, Reason: "patient mismatch", IP: info.IP, UserAgent: info.UserAgent})
		return nil, ErrForbidden
	}
	shares, err := s.repository.ListSharesByRecord(ctx, recordID)
	if err == nil {
		s.recordAudit(ctx, principal, audit.Event{Action: "share.list", Outcome: "allowed", PatientID: record.PatientID, RecordID: record.ID, IP: info.IP, UserAgent: info.UserAgent})
	}
	return shares, err
}

func (s *Service) GetSharedRecord(ctx context.Context, token string, viewer *security.Principal, info audit.RequestInfo) (SharedRecord, error) {
	share, record, err := s.validShare(ctx, token, viewer)
	actor := shareActor(viewer)
	if err != nil {
		s.recordAudit(ctx, actor, audit.Event{Action: "share.view", Outcome: "denied", Reason: err.Error(), IP: info.IP, UserAgent: info.UserAgent})
		return SharedRecord{}, err
	}
	view := buildSharedRecord(record, share, token, s.publicBaseURL)
	s.recordAudit(ctx, actor, audit.Event{Action: "share.view", Outcome: "allowed", PatientID: share.PatientID, RecordID: share.RecordID, ShareID: share.ID, IP: info.IP, UserAgent: info.UserAgent})
	return view, nil
}

func (s *Service) RevokeShare(ctx context.Context, principal security.Principal, recordID string, shareID string, info audit.RequestInfo) (Share, error) {
	if principal.Role != security.RolePatient {
		s.recordAudit(ctx, principal, audit.Event{Action: "share.revoke", Outcome: "denied", ShareID: shareID, Reason: "only patients can revoke shares", IP: info.IP, UserAgent: info.UserAgent})
		return Share{}, ErrForbidden
	}
	share, err := s.repository.GetShare(ctx, shareID)
	if err != nil {
		return Share{}, err
	}
	if share.RecordID != recordID {
		return Share{}, ErrNotFound
	}
	if share.PatientID != principal.PatientID {
		s.recordAudit(ctx, principal, audit.Event{Action: "share.revoke", Outcome: "denied", PatientID: share.PatientID, RecordID: share.RecordID, ShareID: share.ID, Reason: "patient mismatch", IP: info.IP, UserAgent: info.UserAgent})
		return Share{}, ErrForbidden
	}
	now := time.Now().UTC()
	share.RevokedAt = &now
	if err := s.repository.SaveShare(ctx, share); err != nil {
		return Share{}, err
	}
	_ = s.consentLedger.Append(ctx, consent.Event{
		ID:        share.ID,
		At:        now,
		Action:    "share.revoke",
		PatientID: share.PatientID,
		RecordID:  share.RecordID,
		ShareID:   share.ID,
		ActorID:   principal.Subject,
		Scope:     string(share.Scope),
	})
	s.recordAudit(ctx, principal, audit.Event{Action: "share.revoke", Outcome: "allowed", PatientID: share.PatientID, RecordID: share.RecordID, ShareID: share.ID, IP: info.IP, UserAgent: info.UserAgent})
	return share, nil
}

func (s *Service) GetSharedImage(ctx context.Context, token string, viewer *security.Principal, info audit.RequestInfo) (Record, storage.Object, error) {
	share, record, err := s.validShare(ctx, token, viewer)
	actor := shareActor(viewer)
	if err != nil {
		s.recordAudit(ctx, actor, audit.Event{Action: "share.image.download", Outcome: "denied", Reason: err.Error(), IP: info.IP, UserAgent: info.UserAgent})
		return Record{}, storage.Object{}, err
	}
	if !share.Allows("image") {
		s.recordAudit(ctx, actor, audit.Event{Action: "share.image.download", Outcome: "denied", PatientID: share.PatientID, RecordID: share.RecordID, ShareID: share.ID, Reason: "image not in scope", IP: info.IP, UserAgent: info.UserAgent})
		return Record{}, storage.Object{}, ErrForbidden
	}
	object, err := s.store.Get(ctx, record.ObjectKey)
	if err != nil {
		return Record{}, storage.Object{}, err
	}
	s.recordAudit(ctx, actor, audit.Event{Action: "share.image.download", Outcome: "allowed", PatientID: share.PatientID, RecordID: share.RecordID, ShareID: share.ID, IP: info.IP, UserAgent: info.UserAgent})
	return record, object, nil
}

func (s *Service) validShare(ctx context.Context, token string, viewer *security.Principal) (Share, Record, error) {
	if strings.TrimSpace(token) == "" {
		return Share{}, Record{}, ErrUnauthorized
	}
	share, err := s.repository.GetShareByTokenHash(ctx, security.HashToken(token))
	if err != nil {
		return Share{}, Record{}, ErrUnauthorized
	}
	if share.RevokedAt != nil || share.Expired(time.Now().UTC()) {
		return Share{}, Record{}, ErrForbidden
	}
	if share.GranteeID != "" && (viewer == nil || (viewer.Subject != share.GranteeID && viewer.Role != security.RoleAdmin)) {
		return Share{}, Record{}, ErrForbidden
	}
	record, err := s.repository.GetRecord(ctx, share.RecordID)
	if err != nil {
		return Share{}, Record{}, err
	}
	return share, record, nil
}

func shareActor(viewer *security.Principal) security.Principal {
	if viewer != nil {
		return *viewer
	}
	return security.Principal{Subject: "share-token", Role: security.RoleExternal}
}

func (s *Service) recordAudit(ctx context.Context, principal security.Principal, event audit.Event) {
	if s.audit == nil {
		return
	}
	event.ActorID = principal.Subject
	event.Role = string(principal.Role)
	_ = s.audit.Record(ctx, event)
}

func canAccessPatientRecord(principal security.Principal, patientID string) bool {
	if principal.Role == security.RoleAdmin {
		return true
	}
	return principal.Role == security.RolePatient && principal.PatientID == patientID
}

func sanitizeFileName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "\x00", "")
	if name == "." || name == "" {
		return "upload"
	}
	return name
}

func canonicalMIME(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if parsed, _, err := mime.ParseMediaType(value); err == nil {
		return parsed
	}
	return value
}

func safePathPart(value string) string {
	value = strings.TrimSpace(value)
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "..", "_")
	value = replacer.Replace(value)
	if value == "" {
		return "unknown"
	}
	return value
}

func normalizeAllowedFields(scope ShareScope, fields []string) []string {
	if scope == ShareScopeTotal {
		return []string{"metadata", "ocr_text", "image"}
	}
	seen := map[string]struct{}{}
	for _, field := range fields {
		field = strings.TrimSpace(strings.ToLower(field))
		switch field {
		case "ocr_text", "image", "sha256", "file_name", "exam_type", "occurred_at", "content_type", "size_bytes":
			seen[field] = struct{}{}
		}
	}
	if len(seen) == 0 {
		seen["ocr_text"] = struct{}{}
		seen["exam_type"] = struct{}{}
		seen["occurred_at"] = struct{}{}
	}
	normalized := make([]string, 0, len(seen))
	for field := range seen {
		normalized = append(normalized, field)
	}
	return normalized
}

func buildSharedRecord(record Record, share Share, token string, baseURL string) SharedRecord {
	view := SharedRecord{
		RecordID:  record.ID,
		UploadedAt: record.UploadedAt,
		ShareID:   share.ID,
		ExpiresAt: share.ExpiresAt,
	}
	if share.Scope == ShareScopeTotal {
		view.PatientID = record.PatientID
	}
	if share.Allows("file_name") || share.Scope == ShareScopeTotal {
		view.FileName = record.FileName
	}
	if share.Allows("content_type") || share.Scope == ShareScopeTotal {
		view.ContentType = record.ContentType
	}
	if share.Allows("size_bytes") || share.Scope == ShareScopeTotal {
		view.SizeBytes = record.SizeBytes
	}
	if share.Allows("sha256") || share.Scope == ShareScopeTotal {
		view.SHA256 = record.SHA256
	}
	if share.Allows("exam_type") || share.Scope == ShareScopeTotal {
		view.ExamType = record.ExamType
	}
	if share.Allows("occurred_at") || share.Scope == ShareScopeTotal {
		view.OccurredAt = record.OccurredAt
	}
	if share.Allows("ocr_text") {
		view.OCRText = record.OCR.Text
	}
	if share.Allows("image") {
		view.ImageURL = strings.TrimRight(baseURL, "/") + "/v1/shares/" + token + "/image"
	}
	return view
}
