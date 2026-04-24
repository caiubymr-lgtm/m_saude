# How This Project Works

This tutorial is a guided map of the repository. It explains the file structure,
the Kubernetes idea, the role of each backend package, a quick Go language primer,
and how OCR is implemented.

The short version: this project is a Go API plus a Flutter mobile app. The API
accepts medical exam images, runs OCR when possible, encrypts the original file
and metadata, and lets a patient create limited-time share links.

Important: this is a development foundation. Use synthetic test data until the
production gaps in the README are closed, especially real identity, database
storage, object storage, backups, malware scanning, DLP, and compliance review.

## 1. Big Picture

At runtime, the backend looks like this:

```text
Mobile app or curl
        |
        v
Go HTTP API in cmd/api
        |
        v
internal/httpapi routes and request parsing
        |
        v
internal/records business rules
        |
        +--> internal/ocr runs Tesseract for image uploads
        +--> internal/storage encrypts and stores original files
        +--> internal/records repository encrypts metadata and shares
        +--> internal/audit writes encrypted audit events
        +--> internal/security authenticates dev bearer tokens and encrypts data
```

The backend currently uses encrypted files on disk. In local development that
means `./data`. In Kubernetes that means `/var/lib/m-saude`, backed by a
PersistentVolumeClaim.

## 2. File Structure Tour

```text
m_saude/
  cmd/
    api/
      main.go
  internal/
    audit/
    config/
    consent/
    fhir/
    httpapi/
    ocr/
    records/
    security/
    storage/
  deploy/
    k8s/
  docs/
  mobile/
  Dockerfile
  Makefile
  go.mod
  README.md
```

### Root Files

`go.mod`

Defines the Go module name:

```text
github.com/bedrock/m-saude
```

This is how internal packages import each other.

`Makefile`

Convenience commands:

```text
make build        # go build ./cmd/api
make test         # go test ./...
make run          # local run with insecure dev key
make docker-build # builds m-saude-api:local
```

On Windows PowerShell you may prefer running the Go commands directly.

`Dockerfile`

Builds the Go API into a Linux binary, then uses a temporary Debian preparation
stage that installs:

```text
tesseract-ocr
tesseract-ocr-eng
```

That matters because OCR is not built into Go. The Go app shells out to the
Tesseract executable.

The final container image is distroless. The Debian stage is only used while
building the image so it can install Tesseract, copy the `tesseract` binary,
copy OCR language data, and copy the shared libraries reported by `ldd`. The
runtime image has no package manager or shell, which gives it a smaller attack
surface than `debian:bookworm-slim`.

`.env.example`

Shows the environment variables the app understands. The most important ones are:

```text
M_SAUDE_ADDR
M_SAUDE_DATA_DIR
M_SAUDE_PUBLIC_BASE_URL
M_SAUDE_REQUIRE_TLS
M_SAUDE_MASTER_KEY_BASE64
M_SAUDE_DEV_TOKENS
M_SAUDE_OCR_TIMEOUT
```

## 3. How Startup Works

The backend starts in:

```text
cmd/api/main.go
```

This file is the composition root. That means it wires all dependencies together.
It does not contain most of the business logic.

Startup flow:

1. Load configuration from environment variables.
2. Create the AES-256-GCM sealer from `M_SAUDE_MASTER_KEY_BASE64`.
3. Create encrypted file storage for original uploads.
4. Create the encrypted metadata repository.
5. Create the encrypted audit sink.
6. Create the OCR engine.
7. Create the static-token authenticator.
8. Create the records service.
9. Create the HTTP server and routes.
10. Listen until the process receives `SIGINT` or `SIGTERM`.

The important idea is dependency injection. `main.go` chooses the concrete
implementations, then passes them into the service:

```text
records.ServiceDeps{
  Store:         objectStore,
  Repository:    repository,
  Audit:         auditSink,
  ConsentLedger: consentLedger,
  OCR:           ocrEngine,
}
```

That makes it easier later to replace local files with S3, PostgreSQL, or a real
ledger without rewriting the HTTP handlers.

## 4. Configuration

Configuration lives in:

```text
internal/config/config.go
```

`config.Load()` reads environment variables and returns a `Config` struct.

Important behavior:

- If `M_SAUDE_MASTER_KEY_BASE64` is missing, the app refuses to start.
- For local-only development, `M_SAUDE_ALLOW_INSECURE_DEV_KEY=true` allows a
  hard-coded dev key.
- The master key must decode to exactly 32 bytes.
- Upload MIME types are allow-listed.
- The maximum upload size defaults to 15 MiB.
- The default OCR timeout is 30 seconds.
- Dev bearer tokens are parsed from `M_SAUDE_DEV_TOKENS`.

Local development example:

```powershell
$env:M_SAUDE_ALLOW_INSECURE_DEV_KEY="true"
$env:M_SAUDE_ADDR="0.0.0.0:8080"
$env:M_SAUDE_PUBLIC_BASE_URL="http://YOUR_PC_IP:8080"
go run ./cmd/api
```

Production-like example:

```bash
export M_SAUDE_MASTER_KEY_BASE64="$(openssl rand -base64 32)"
export M_SAUDE_REQUIRE_TLS=true
go run ./cmd/api
```

## 5. HTTP API Layer

The HTTP package lives in:

```text
internal/httpapi/
  server.go
  handlers.go
  middleware.go
```

### `server.go`

Defines the routes:

```text
GET    /healthz
POST   /v1/exams/upload
GET    /v1/exams
GET    /v1/exams/{record_id}
GET    /v1/exams/{record_id}/image
GET    /v1/exams/{record_id}/shares
POST   /v1/exams/{record_id}/shares
DELETE /v1/exams/{record_id}/shares/{share_id}
GET    /v1/fhir/DocumentReference/{record_id}
GET    /v1/shares/{token}
GET    /v1/shares/{token}/image
```

This project uses Go's standard `net/http` router. The pattern syntax like
`GET /v1/exams/{record_id}` is supported by modern Go versions.

### `middleware.go`

Adds cross-cutting HTTP behavior:

- `withAuth` checks `Authorization: Bearer ...` and places the authenticated
  principal in the request context.
- `requireTLSMiddleware` blocks non-HTTPS requests when `M_SAUDE_REQUIRE_TLS`
  is true, except for `/healthz`.
- `securityHeaders` adds basic defensive response headers:
  - `X-Content-Type-Options: nosniff`
  - `Referrer-Policy: no-referrer`
  - `Cache-Control: no-store`

### `handlers.go`

Handlers translate HTTP requests into service calls.

Example upload flow in the handler:

1. Read the authenticated principal from context.
2. Limit the request body with `http.MaxBytesReader`.
3. Parse the multipart form.
4. Read the uploaded file bytes.
5. Detect or read the content type.
6. Parse the optional exam date.
7. Call `service.UploadExam(...)`.
8. Return JSON.

The handler does not decide who is allowed to upload or how sharing works. Those
rules live in `internal/records`.

## 6. Business Logic Layer

The records package lives in:

```text
internal/records/
  model.go
  service.go
  repository.go
  errors.go
```

### `model.go`

Defines the main application data types:

- `Record`: metadata for an uploaded exam.
- `OCRResult`: OCR status, text, engine, error, and duration.
- `Share`: a time-limited access grant.
- `SharedRecord`: the filtered record view returned through a share token.
- `UploadInput`: input from the upload handler.
- `CreateShareInput`: input from the share creation handler.

### `service.go`

This is the heart of the backend.

`UploadExam`:

1. Requires the caller to be a patient or admin.
2. Requires a patient identity.
3. Rejects empty files.
4. Enforces max upload size.
5. Checks the content type against the allow-list.
6. Runs OCR.
7. Creates a record ID.
8. Computes SHA-256 for the file.
9. Builds an object key like:

   ```text
   patients/{patient_id}/records/{record_id}/original
   ```

10. Stores the encrypted original file.
11. Saves encrypted metadata.
12. Writes an encrypted audit event.

`CreateShare`:

1. Requires the caller to be a patient.
2. Confirms the record belongs to that patient.
3. Validates the share scope: `partial` or `total`.
4. Enforces the maximum share TTL.
5. Generates a secret token.
6. Stores only a hash of that token.
7. Saves the share metadata.
8. Returns the plaintext token once.

`GetSharedRecord`:

1. Hashes the incoming token.
2. Looks up the stored share.
3. Rejects revoked or expired shares.
4. If a `grantee_id` was set, requires a matching authenticated doctor,
   hospital, or admin.
5. Returns only the fields allowed by the share.

### `repository.go`

Defines the `Repository` interface and the encrypted file-backed implementation.

The repository stores metadata and shares in one encrypted JSON state file:

```text
{data_dir}/metadata/state.enc
```

It uses a mutex so concurrent requests do not write the file at the same time.
For a real production system, this should become PostgreSQL or another
transactional database.

## 7. Storage Layer

Storage lives in:

```text
internal/storage/
  object_store.go
  encrypted_file_store.go
```

`object_store.go` defines an interface:

```go
type Store interface {
    Put(ctx context.Context, input PutObjectInput) error
    Get(ctx context.Context, key string) (Object, error)
}
```

`encrypted_file_store.go` implements that interface using files on disk.

For each uploaded object, it writes:

```text
{object_key}.bin.enc
{object_key}.meta.enc
```

The body and metadata are encrypted separately. The object key is validated to
avoid path traversal.

This package is intentionally shaped like an object store. Later, it can be
replaced by S3, GCS, or another blob storage backend.

## 8. Security Layer

Security lives in:

```text
internal/security/
  auth.go
  crypto.go
```

### Authentication

`auth.go` currently implements static bearer tokens for development.

The default development tokens are:

```text
patient-dev-token
doctor-dev-token
hospital-dev-token
```

Each token maps to a `Principal`:

```go
type Principal struct {
    Subject   string
    Role      Role
    PatientID string
}
```

Production should replace this with OIDC/JWT validation.

### Encryption

`crypto.go` wraps AES-256-GCM in a `Sealer`.

`Seal`:

1. Generates a random nonce.
2. Encrypts plaintext with AES-GCM.
3. Prefixes the result with a small magic header.

`Open`:

1. Checks the magic header.
2. Extracts the nonce.
3. Decrypts and authenticates the ciphertext.

The code also creates random IDs and share tokens:

```go
security.NewID("rec")        // rec_xxx
security.NewSecretToken("shr") // shr_xxx
```

Share tokens are not stored directly. Their SHA-256 hash is stored instead.

## 9. Audit and Consent

Audit lives in:

```text
internal/audit/audit.go
```

Every audit event is:

1. JSON encoded.
2. Encrypted.
3. Base64 encoded.
4. Appended as one line to:

```text
{data_dir}/audit/audit.encjsonl
```

Consent lives in:

```text
internal/consent/ledger.go
```

The current ledger is a no-op implementation. It exists to keep a clean boundary
for later replacement with a real immutable consent ledger.

## 10. FHIR Projection

FHIR support lives in:

```text
internal/fhir/document_reference.go
```

It turns a local `records.Record` into a simple FHIR-like `DocumentReference`
JSON document.

This is not a complete FHIR implementation. It is a starting projection so the
record can be represented in an EHR-friendly shape.

## 11. Mobile App

The Flutter app lives in:

```text
mobile/
```

The main file is:

```text
mobile/lib/main.dart
```

The app:

- Stores the API base URL and patient token in local preferences.
- Calls `/healthz` to test the connection.
- Lets the patient pick or capture an image.
- Uploads the image to `/v1/exams/upload`.
- Lists saved exams.
- Creates partial or total share links.
- Lists and revokes shares.

For local phone testing, the API must be reachable from the phone. Use either
your computer's LAN IP or Android USB reverse:

```powershell
adb reverse tcp:8080 tcp:8080
flutter run --dart-define API_BASE_URL=http://127.0.0.1:8080
```

For Android emulator:

```powershell
flutter run --dart-define API_BASE_URL=http://10.0.2.2:8080
```

## 12. Kubernetes Infrastructure Idea

Kubernetes is a way to describe and run the backend container in a repeatable
environment.

The manifests live in:

```text
deploy/k8s/
  namespace.yaml
  configmap.yaml
  secret.example.yaml
  deployment.yaml
  service.yaml
  pvc.yaml
  networkpolicy.yaml
```

### Kubernetes Mental Model

Think of it like this:

```text
Cluster
  Namespace: m-saude
    ConfigMap: normal app settings
    Secret: sensitive app settings
    PVC: persistent disk claim
    Deployment: desired API pod
      Pod
        Container: m-saude-api
        Volume mount: /var/lib/m-saude
        Memory tmpfs: /tmp
    Service: stable internal address for the pod
    NetworkPolicy: network restrictions
```

### `namespace.yaml`

Creates a namespace called:

```text
m-saude
```

A namespace is a logical folder inside the cluster.

### `configmap.yaml`

Stores non-secret configuration:

```text
M_SAUDE_ADDR=:8080
M_SAUDE_DATA_DIR=/var/lib/m-saude
M_SAUDE_PUBLIC_BASE_URL=https://api.example.com
M_SAUDE_REQUIRE_TLS=true
M_SAUDE_MAX_UPLOAD_BYTES=15728640
M_SAUDE_MAX_SHARE_TTL=72h
M_SAUDE_OCR_TIMEOUT=30s
M_SAUDE_ALLOWED_MIMES=...
```

The deployment injects these values into the container environment.

### `secret.example.yaml`

Template for sensitive values:

```text
M_SAUDE_MASTER_KEY_BASE64
M_SAUDE_DEV_TOKENS
```

Do not commit a real Kubernetes secret containing production values.

### `pvc.yaml`

Requests persistent storage:

```text
20Gi
ReadWriteOnce
```

The API stores encrypted objects, metadata, and audit logs here. Without this
volume, data would disappear when the pod is replaced.

### `deployment.yaml`

Runs the API container.

Important settings:

- `replicas: 1`: one API pod.
- `image: m-saude-api:local`: placeholder image name for local/kind testing.
- `runAsNonRoot: true`: do not run the container as root.
- `readOnlyRootFilesystem: true`: the container filesystem is read-only.
- `/var/lib/m-saude`: persistent writable data directory.
- `/tmp`: memory-backed scratch space for OCR temp files.
- Health probes call `/healthz`.

For real Kubernetes, you will change:

```text
image: m-saude-api:local
```

to something like:

```text
image: ghcr.io/YOUR_ACCOUNT/m-saude-api:TAG
```

### `service.yaml`

Creates a stable internal address for the API:

```text
type: ClusterIP
```

That means it is reachable inside the cluster, not directly from the public
internet.

For local testing against a cluster:

```powershell
kubectl port-forward -n m-saude svc/m-saude-api 8080:80
```

For external mobile testers, you would usually add an Ingress or change exposure
to a cloud load balancer. That is when costs and TLS/domain setup enter the
picture.

### `networkpolicy.yaml`

Restricts traffic to and from the API pod.

It allows:

- Ingress to TCP 8080 from namespaces.
- Egress to TCP 443.
- Egress to DNS on TCP/UDP 53.

This is a starting point. Real policies need to match the specific ingress
controller, DNS implementation, database, object store, and identity provider
you use.

## 13. How a Request Moves Through Kubernetes

With the current `ClusterIP` service and port-forward:

```text
Your laptop
  |
  | kubectl port-forward localhost:8080 -> service/m-saude-api:80
  v
Kubernetes Service
  |
  v
API Pod on port 8080
  |
  +--> /tmp memory volume for OCR scratch files
  +--> /var/lib/m-saude persistent volume for encrypted data
```

With a public load balancer or ingress:

```text
Phone
  |
  v
Public HTTPS endpoint
  |
  v
Ingress or LoadBalancer
  |
  v
Kubernetes Service
  |
  v
API Pod
```

If `M_SAUDE_REQUIRE_TLS=true`, the app expects requests to be HTTPS or to have:

```text
X-Forwarded-Proto: https
```

Ingress controllers usually set this header.

## 14. Quick Go Tutorial for This Project

Go is a small language. This project uses a few core Go ideas repeatedly.

### Packages

Every `.go` file begins with a package declaration:

```go
package records
```

Files in the same folder usually share the same package and can use each other's
exported and unexported identifiers.

### Imports

Imports bring in standard library or local packages:

```go
import (
    "context"
    "time"

    "github.com/bedrock/m-saude/internal/security"
)
```

The standard library is used heavily here. There are no backend third-party Go
dependencies yet.

### Exported vs Unexported Names

In Go, capitalization matters.

```go
type Service struct {}      // exported outside package
func NewService(...) *Service // exported outside package
func sanitizeFileName(...)    // private to package
```

If a name starts with a capital letter, other packages can use it.

### Structs

Structs group fields:

```go
type Record struct {
    ID          string
    PatientID   string
    ContentType string
    UploadedAt  time.Time
}
```

JSON tags control API field names:

```go
ID string `json:"id"`
```

### Methods

Methods are functions attached to a type:

```go
func (s *Service) UploadExam(...) (Record, error) {
    ...
}
```

Here, `(s *Service)` is the receiver. It means the method operates on a
`Service`.

### Interfaces

Interfaces describe behavior:

```go
type Store interface {
    Put(ctx context.Context, input PutObjectInput) error
    Get(ctx context.Context, key string) (Object, error)
}
```

The service only needs something that satisfies `Store`. Today that is the
encrypted file store. Later it could be S3.

This is one of the main design ideas in the repo.

### Errors

Go returns errors explicitly:

```go
record, err := s.repository.GetRecord(ctx, recordID)
if err != nil {
    return Record{}, err
}
```

The HTTP layer translates service errors into HTTP status codes.

### Context

`context.Context` carries cancellation, timeouts, and request-scoped values:

```go
func (s *Service) UploadExam(ctx context.Context, ...)
```

OCR uses context to stop Tesseract if it takes too long.

### HTTP Handlers

An HTTP handler receives:

```go
func (s *Server) uploadExam(w http.ResponseWriter, r *http.Request)
```

- `w` writes the response.
- `r` contains the request.

### Common Commands

Run tests:

```powershell
go test ./...
```

Run the API:

```powershell
$env:M_SAUDE_ALLOW_INSECURE_DEV_KEY="true"
go run ./cmd/api
```

Build the binary:

```powershell
go build ./cmd/api
```

Build the Docker image:

```powershell
docker build -t m-saude-api:local .
```

## 15. OCR: How It Is Implemented

OCR lives in:

```text
internal/ocr/ocr.go
```

The package defines an interface:

```go
type Engine interface {
    Extract(ctx context.Context, content []byte, contentType string) Result
}
```

The records service depends on this interface, not directly on Tesseract. The
current implementation is:

```go
type Tesseract struct {
    path    string
    timeout time.Duration
}
```

### When OCR Runs

OCR is attempted during `UploadExam`.

In `internal/records/service.go`:

```go
ocrResult := s.ocr.Extract(ctx, input.Content, contentType)
```

That happens before the file and metadata are saved.

### What File Types Get OCR

OCR only runs when the content type starts with:

```text
image/
```

Examples:

```text
image/jpeg
image/png
image/tiff
image/webp
```

For PDFs, OCR is skipped with:

```text
OCR only attempted for image uploads
```

This means PDF upload may be allowed, but PDF OCR is not implemented yet.

### How Tesseract Is Found

If `M_SAUDE_TESSERACT_PATH` is configured, the app uses that path.

If not, the app tries:

```go
exec.LookPath("tesseract")
```

So the `tesseract` executable must be available on the system `PATH`.

The Docker image installs it with apt:

```dockerfile
apt-get install -y --no-install-recommends tesseract-ocr tesseract-ocr-eng
```

### Step-by-Step OCR Flow

When an image is uploaded:

1. `UploadExam` receives the image bytes.
2. `records.Service` calls `ocr.Extract`.
3. `ocr.Extract` checks that the MIME type starts with `image/`.
4. It finds the `tesseract` executable.
5. It creates a temporary file.
6. It writes the uploaded image bytes into that temp file.
7. It runs:

   ```text
   tesseract {temp_file} stdout --psm 6
   ```

8. It captures stdout as OCR text.
9. It captures stderr for errors.
10. It deletes the temp file.
11. It returns an OCR result.

The result is copied into the saved record:

```go
OCR: OCRResult{
    Text:           ocrResult.Text,
    Status:         ocrResult.Status,
    Engine:         ocrResult.Engine,
    Error:          ocrResult.Error,
    DurationMillis: ocrResult.DurationMillis,
}
```

### OCR Status Values

The current OCR statuses are:

```text
skipped
failed
completed
```

`skipped` means OCR was not attempted, usually because the upload was not an
image or Tesseract was not configured.

`failed` means OCR was attempted but something went wrong, such as:

- Could not create a temp file.
- Could not write the temp file.
- Tesseract returned an error.
- The timeout expired.

`completed` means Tesseract finished and the app stored the trimmed stdout text.

### Timeout Behavior

OCR uses a context timeout:

```go
context.WithTimeout(ctx, t.timeout)
```

The default config is 30 seconds.

If Tesseract takes too long, the command is killed and the OCR result becomes:

```text
status: failed
error: context deadline exceeded
```

### Kubernetes OCR Detail

In Kubernetes, the container filesystem is read-only:

```yaml
readOnlyRootFilesystem: true
```

But OCR needs a temp file. The deployment mounts a memory-backed `/tmp`:

```yaml
volumes:
  - name: tmp
    emptyDir:
      medium: Memory
      sizeLimit: 128Mi
```

That allows Tesseract scratch files without making the whole container writable.

## 16. End-to-End Upload Example

Here is the full path of an exam upload:

```text
Flutter app
  |
  | POST /v1/exams/upload
  | Authorization: Bearer patient-dev-token
  | multipart file + exam_type + occurred_at
  v
internal/httpapi.uploadExam
  |
  | parses request
  v
internal/records.Service.UploadExam
  |
  | validates role, size, MIME type
  | runs OCR
  | creates record ID and SHA-256
  v
internal/storage.EncryptedFileStore.Put
  |
  | encrypts original file
  v
internal/records.EncryptedFileRepository.SaveRecord
  |
  | encrypts metadata state
  v
internal/audit.EncryptedJSONLSink.Record
  |
  | appends encrypted audit line
  v
JSON response to app
```

## 17. What To Learn Next

Good next steps, in order:

1. Run the backend locally and call `/healthz`.
2. Upload one synthetic image from curl.
3. Run the Flutter app against your local IP.
4. Inspect the generated `data/` directory.
5. Build the Docker image.
6. Run the container locally.
7. Try the Kubernetes manifests in a local cluster or Linode LKE.
8. Add real tests around `records.Service`.
9. Replace static tokens with JWT/OIDC.
10. Replace encrypted local metadata with PostgreSQL.
11. Replace local object files with S3/GCS-style object storage.
