# Architecture

## Layered Design

```mermaid
flowchart TD
    UI["Mobile/Web App"] --> API["Presentation: Go HTTP API"]
    API --> APP["Application: records, OCR, consent, sharing"]
    APP --> INT["Integration: OCR engine, FHIR, future EHR APIs"]
    APP --> DATA["Data: encrypted objects and metadata repository"]
    APP --> SEC["Security: auth, RBAC, audit, consent ledger boundary"]
```

## Current Request Flow

1. Patient uploads an image with a bearer token.
2. API validates role, size, and MIME type.
3. OCR runs before durable storage when the upload is an image.
4. Image bytes are encrypted and stored.
5. OCR text and metadata are encrypted into the metadata repository.
6. An encrypted audit event is appended.
7. Patient can create a time-limited share token with total or partial fields.

## Data Minimization

The upload API derives patient identity from auth context and does not require name, address, phone, email, or national IDs. Metadata is limited to file attributes, exam type, optional exam date, OCR result, and ownership IDs.

## FHIR

The API exposes a starter `DocumentReference` projection at:

```text
GET /v1/fhir/DocumentReference/{record_id}
```

For full EHR exchange, add FHIR validation, OAuth scopes, SMART-on-FHIR flows, and richer resource mapping.

## Consent Sharing

Shares store only a hash of the token. The plaintext token is returned once at creation. Partial sharing supports scoped fields such as `ocr_text`, `image`, `exam_type`, `occurred_at`, `sha256`, `content_type`, and `size_bytes`.

The `internal/consent` package is an application boundary for an immutable consent ledger. It is currently a no-op implementation so the API can run locally; production can replace it with a managed ledger or blockchain-backed writer.
