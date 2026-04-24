package records

import (
	"time"
)

type OCRResult struct {
	Text           string `json:"text,omitempty"`
	Status         string `json:"status"`
	Engine         string `json:"engine"`
	Error          string `json:"error,omitempty"`
	DurationMillis int64  `json:"duration_millis"`
}

type Record struct {
	ID          string     `json:"id"`
	PatientID   string     `json:"patient_id"`
	ObjectKey   string     `json:"-"`
	FileName    string     `json:"file_name,omitempty"`
	ContentType string     `json:"content_type"`
	SizeBytes   int64      `json:"size_bytes"`
	SHA256      string     `json:"sha256"`
	ExamType    string     `json:"exam_type,omitempty"`
	OccurredAt  *time.Time `json:"occurred_at,omitempty"`
	UploadedAt  time.Time  `json:"uploaded_at"`
	CreatedBy   string     `json:"created_by"`
	OCR          OCRResult  `json:"ocr"`
}

type ShareScope string

const (
	ShareScopeTotal   ShareScope = "total"
	ShareScopePartial ShareScope = "partial"
)

type Share struct {
	ID            string     `json:"id"`
	TokenHash     string     `json:"-"`
	RecordID      string     `json:"record_id"`
	PatientID     string     `json:"patient_id"`
	CreatedBy     string     `json:"created_by"`
	GranteeID     string     `json:"grantee_id,omitempty"`
	Scope         ShareScope `json:"scope"`
	AllowedFields []string   `json:"allowed_fields,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
}

func (s Share) Expired(now time.Time) bool {
	return !s.ExpiresAt.IsZero() && now.After(s.ExpiresAt)
}

func (s Share) Allows(field string) bool {
	if s.Scope == ShareScopeTotal {
		return true
	}
	for _, allowed := range s.AllowedFields {
		if allowed == field {
			return true
		}
	}
	return false
}

type UploadInput struct {
	FileName    string
	ContentType string
	Content     []byte
	ExamType    string
	OccurredAt  *time.Time
}

type CreateShareInput struct {
	Scope            ShareScope `json:"scope"`
	ExpiresInMinutes int        `json:"expires_in_minutes"`
	GranteeID        string     `json:"grantee_id,omitempty"`
	AllowedFields    []string   `json:"allowed_fields,omitempty"`
}

type CreateShareResult struct {
	Share Share  `json:"share"`
	Token string `json:"token"`
	URL   string `json:"url"`
}

type SharedRecord struct {
	RecordID    string     `json:"record_id"`
	PatientID   string     `json:"patient_id,omitempty"`
	FileName    string     `json:"file_name,omitempty"`
	ContentType string     `json:"content_type,omitempty"`
	SizeBytes   int64      `json:"size_bytes,omitempty"`
	SHA256      string     `json:"sha256,omitempty"`
	ExamType    string     `json:"exam_type,omitempty"`
	OccurredAt  *time.Time `json:"occurred_at,omitempty"`
	UploadedAt  time.Time  `json:"uploaded_at"`
	OCRText     string     `json:"ocr_text,omitempty"`
	ImageURL    string     `json:"image_url,omitempty"`
	ShareID     string     `json:"share_id"`
	ExpiresAt   time.Time  `json:"expires_at"`
}
