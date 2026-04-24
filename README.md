# M Saude Backend

Secure backend starter for storing medical exam images, running OCR, and letting patients create time-limited sharing links for doctors and hospitals.

This is an early backend foundation. It intentionally uses only the Go standard library so it can start cleanly before adding production dependencies such as OIDC/JWT validation, AWS SDK S3 storage, PostgreSQL/Aurora, or managed ledger integrations.

## What Is Implemented

- Go HTTP API for exam upload, list, detail, image download, temporary sharing, and FHIR `DocumentReference`.
- OCR adapter that tries Tesseract first for image uploads, then stores the encrypted image and OCR result.
- AES-256-GCM encryption at rest for uploaded objects, metadata state, and audit log lines.
- Patient-owned access model with role-based authorization boundaries.
- Patient-controlled sharing with `total` or `partial` scopes and expiring bearer-style share tokens.
- Audit events for upload, list, view, image download, and share access.
- Dockerfile and Kubernetes starter manifests with non-root execution, read-only root filesystem, tmpfs OCR scratch space, health probes, and network policy.

## Local Run

Go is required locally:

```powershell
$env:M_SAUDE_ALLOW_INSECURE_DEV_KEY="true"
go run ./cmd/api
```

For anything beyond local development, set a real encryption key:

```bash
export M_SAUDE_MASTER_KEY_BASE64="$(openssl rand -base64 32)"
go run ./cmd/api
```

Default development bearer tokens:

- Patient: `patient-dev-token`
- Doctor: `doctor-dev-token`
- Hospital: `hospital-dev-token`

## Mobile App

The Flutter app lives in [mobile](mobile). For physical-phone testing, see [docs/mobile-local-run.md](docs/mobile-local-run.md).

For a guided explanation of the repository structure, Kubernetes manifests, Go
code, and OCR flow, see [docs/how-this-works-tutorial.md](docs/how-this-works-tutorial.md).

## API Sketch

Upload an exam image:

```bash
curl -X POST http://localhost:8080/v1/exams/upload \
  -H "Authorization: Bearer patient-dev-token" \
  -F "file=@exam.png;type=image/png" \
  -F "exam_type=blood_test" \
  -F "occurred_at=2026-04-24"
```

Create a partial share:

```bash
curl -X POST http://localhost:8080/v1/exams/{record_id}/shares \
  -H "Authorization: Bearer patient-dev-token" \
  -H "Content-Type: application/json" \
  -d '{"scope":"partial","expires_in_minutes":60,"allowed_fields":["ocr_text","exam_type","occurred_at"]}'
```

Set `grantee_id` to require both the share link and that doctor/hospital bearer identity.

Fetch a shared record:

```bash
curl http://localhost:8080/v1/shares/{share_token}
```

List shares for an exam:

```bash
curl http://localhost:8080/v1/exams/{record_id}/shares \
  -H "Authorization: Bearer patient-dev-token"
```

Revoke a share:

```bash
curl -X DELETE http://localhost:8080/v1/exams/{record_id}/shares/{share_id} \
  -H "Authorization: Bearer patient-dev-token"
```

FHIR view:

```bash
curl http://localhost:8080/v1/fhir/DocumentReference/{record_id} \
  -H "Authorization: Bearer patient-dev-token"
```

## Storage Direction

Do not use a writable DuckDB native database file on an S3-mounted filesystem for this workload. The current design uses encrypted object storage semantics and a replaceable metadata repository boundary. Production should move to:

- S3 with SSE-KMS and bucket policies for encrypted exam objects.
- PostgreSQL/Aurora for transactional metadata, consents, revocation, and audit indexes.
- DuckDB only for analytics over de-identified Parquet/Iceberg data in S3, not as the operational medical-record database.

See [docs/storage-decision.md](docs/storage-decision.md).

## Production Gaps To Close Next

- Replace static dev tokens with OIDC/JWT validation and MFA-capable identity.
- Replace encrypted local metadata file with PostgreSQL/Aurora and migrations.
- Add AWS S3 object store implementation using SSE-KMS and presigned delivery controls.
- Add consent revocation endpoint and notification flow.
- Add malware scanning and image/PDF content validation before durable storage.
- Add DLP alerts, SIEM export, backup/restore, retention policies, and formal HIPAA/GDPR legal review.
