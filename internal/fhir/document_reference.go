package fhir

import "github.com/bedrock/m-saude/internal/records"

func DocumentReference(record records.Record, baseURL string) map[string]any {
	status := "current"
	if record.OCR.Status == "failed" {
		status = "current"
	}

	content := map[string]any{
		"attachment": map[string]any{
			"contentType": record.ContentType,
			"title":       record.FileName,
			"size":        record.SizeBytes,
			"hash":        record.SHA256,
			"url":         baseURL + "/v1/exams/" + record.ID + "/image",
		},
	}

	doc := map[string]any{
		"resourceType": "DocumentReference",
		"id":           record.ID,
		"status":       status,
		"docStatus":    "final",
		"subject": map[string]any{
			"reference": "Patient/" + record.PatientID,
		},
		"date":    record.UploadedAt.Format("2006-01-02T15:04:05Z07:00"),
		"content": []any{content},
	}

	if record.OccurredAt != nil {
		doc["context"] = map[string]any{
			"period": map[string]any{
				"start": record.OccurredAt.Format("2006-01-02T15:04:05Z07:00"),
			},
		}
	}
	if record.ExamType != "" {
		doc["type"] = map[string]any{
			"text": record.ExamType,
		}
	}
	if record.OCR.Text != "" {
		doc["description"] = "OCR text available in the M Saude record metadata"
	}
	return doc
}
