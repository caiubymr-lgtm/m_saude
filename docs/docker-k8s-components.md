# Docker & Kubernetes Components — How They Work Together

This document walks through every Docker and Kubernetes file in this project, explaining what each piece does and exactly how they connect at runtime.

---

## 1. The Docker Image (`Dockerfile`)

The `Dockerfile` uses a **three-stage build** to produce the smallest and most secure possible image.

```
Stage 1 (build)  →  Stage 2 (tesseract-runtime)  →  Stage 3 (final distroless image)
```

### Stage 1 — `build` (golang:1.22-bookworm)

```dockerfile
FROM golang:1.22-bookworm AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/m-saude-api ./cmd/api
```

- Copies only the Go source files (no test files, no docs).
- `CGO_ENABLED=0` produces a fully static binary — no C runtime needed.
- `-trimpath -ldflags="-s -w"` strips debug info, shrinking the binary.
- Output: a single binary at `/out/m-saude-api`.

### Stage 2 — `tesseract-runtime` (debian:bookworm-slim)

```dockerfile
FROM debian:bookworm-slim AS tesseract-runtime
RUN apt-get install -y tesseract-ocr tesseract-ocr-eng ...
```

- Installs Tesseract OCR and the English language pack.
- Uses `ldd` to find every shared library Tesseract depends on, then copies them into `/distroless-root/`.
- This is a **surgical extraction**: only the files needed to run `tesseract` are kept, not the full Debian system.
- Pre-creates `/distroless-root/var/lib/m-saude` with UID/GID `65532` (the nonroot user of the final image).

### Stage 3 — Final image (`gcr.io/distroless/base-debian12:nonroot`)

```dockerfile
FROM gcr.io/distroless/base-debian12:nonroot
COPY --from=tesseract-runtime /distroless-root/ /
COPY --from=build /out/m-saude-api /usr/local/bin/m-saude-api
ENV TESSDATA_PREFIX=/usr/share/tesseract-ocr/5/tessdata
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/m-saude-api"]
```

- The distroless base has no shell, no package manager, no OS utilities — just enough libc to run a binary.
- The Tesseract files from Stage 2 and the Go binary from Stage 1 are layered on top.
- `EXPOSE 8080` declares the port the API listens on (matched by the Kubernetes Service and Deployment).
- The container always runs as UID `65532` (nonroot). There is no way to `exec` a shell into it.

**Data flow at build time:**

```
Go source  ──►  [Stage 1 builder]  ──►  static binary
Debian apt ──►  [Stage 2 extractor] ──►  Tesseract + libs
                                           ↓
                                    [Stage 3 distroless]
                                    Final image (~50 MB)
```

---

## 2. Kubernetes Components (`deploy/k8s/`)

Every YAML file creates one or more **Kubernetes objects**. They all live in the `m-saude` namespace and reference each other by name.

### 2.1 Namespace (`namespace.yaml`)

```yaml
kind: Namespace
metadata:
  name: m-saude
```

- A logical boundary inside the cluster. All other objects specify `namespace: m-saude`.
- Isolates resources from other workloads running in the same cluster (prevents accidental name collisions).
- **Must be applied first**, before any other manifest.

### 2.2 ConfigMap (`configmap.yaml`)

```yaml
kind: ConfigMap
metadata:
  name: m-saude-api
data:
  M_SAUDE_ADDR: ":8080"
  M_SAUDE_DATA_DIR: "/var/lib/m-saude"
  M_SAUDE_PUBLIC_BASE_URL: "https://api.example.com"
  M_SAUDE_REQUIRE_TLS: "true"
  M_SAUDE_MAX_UPLOAD_BYTES: "15728640"   # 15 MB
  M_SAUDE_MAX_SHARE_TTL: "72h"
  M_SAUDE_OCR_TIMEOUT: "30s"
  M_SAUDE_ALLOWED_MIMES: "image/jpeg,image/png,..."
```

- Holds **non-secret** configuration that is injected into the container as environment variables via `envFrom.configMapRef`.
- Changing a value here and re-applying the manifest does **not** restart the pod automatically — a rollout is needed.
- `M_SAUDE_DATA_DIR` must match the `mountPath` of the PVC volume in the Deployment (`/var/lib/m-saude`).

### 2.3 Secret (`secret.example.yaml`)

```yaml
kind: Secret
stringData:
  M_SAUDE_MASTER_KEY_BASE64: "replace-with-output-of-openssl-rand-base64-32"
  M_SAUDE_DEV_TOKENS: "patient-dev-token:patient-demo:patient:patient-demo,..."
```

- Holds **sensitive** values. Kubernetes stores these base64-encoded in etcd (encrypt-at-rest in production).
- Injected into the pod via `envFrom.secretRef` — same mechanism as the ConfigMap, just a separate object so RBAC can restrict who can read it.
- The `MASTER_KEY` is used by `internal/security/crypto.go` to derive encryption keys for every record stored on disk.

### 2.4 PersistentVolumeClaim (`pvc.yaml`)

```yaml
kind: PersistentVolumeClaim
metadata:
  name: m-saude-data
spec:
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 20Gi
```

- Requests a 20 GiB block volume from the cluster's storage provisioner.
- `ReadWriteOnce` means only one node can mount it at a time — consistent with the single-replica Deployment.
- The Deployment references this PVC by name (`claimName: m-saude-data`) and mounts it at `/var/lib/m-saude` inside the container — the same path `M_SAUDE_DATA_DIR` points to.
- All encrypted exam files and the metadata repository are persisted here. Deleting the pod does **not** delete this volume.

### 2.5 Deployment (`deployment.yaml`)

This is the central object — it ties everything else together.

```yaml
kind: Deployment
metadata:
  name: m-saude-api
spec:
  replicas: 1
  selector:
    matchLabels:
      app: m-saude-api
  template:
    ...
```

Key sections explained:

#### Pod Security Context
```yaml
securityContext:
  runAsNonRoot: true
  runAsUser: 65532          # matches the distroless nonroot UID
  runAsGroup: 65532
  fsGroup: 65532            # PVC files are owned by this GID
  fsGroupChangePolicy: OnRootMismatch
  seccompProfile:
    type: RuntimeDefault    # kernel-level syscall filter
```
Enforces that the process runs as a non-root user and only makes approved syscalls.

#### Container
```yaml
containers:
  - name: api
    image: m-saude-api:local
    imagePullPolicy: IfNotPresent   # uses the locally-built image (docker build)
    ports:
      - name: http
        containerPort: 8080
    envFrom:
      - configMapRef:
          name: m-saude-api   # ← pulls all keys from ConfigMap
      - secretRef:
          name: m-saude-api   # ← pulls all keys from Secret
```

- `image: m-saude-api:local` is the tag you give when running `docker build -t m-saude-api:local .`.
- `envFrom` flattens all ConfigMap and Secret keys into environment variables visible to the Go binary.

#### Health Probes
```yaml
readinessProbe:
  httpGet: { path: /healthz, port: http }
  initialDelaySeconds: 5
  periodSeconds: 10
livenessProbe:
  httpGet: { path: /healthz, port: http }
  initialDelaySeconds: 10
  periodSeconds: 20
```
- **Readiness**: pod only receives traffic after `/healthz` returns 200. Prevents routing to a pod that hasn't finished starting.
- **Liveness**: if `/healthz` fails, Kubernetes restarts the container. Guards against deadlocks or corruption.

#### Container Security Context
```yaml
securityContext:
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true    # nothing can be written to the container layer
  capabilities:
    drop: [ALL]                   # no Linux capabilities
```
`readOnlyRootFilesystem: true` is why two volumes are needed:

#### Volumes
```yaml
volumes:
  - name: data
    persistentVolumeClaim:
      claimName: m-saude-data     # ← the 20 GiB PVC
  - name: tmp
    emptyDir:
      medium: Memory              # RAM-backed, not disk
      sizeLimit: 128Mi
volumeMounts:
  - name: data
    mountPath: /var/lib/m-saude   # persisted exam data
  - name: tmp
    mountPath: /tmp               # OCR scratch space (lost on restart)
```
- The PVC gives the app a writable, durable location for encrypted records.
- The RAM-backed `emptyDir` at `/tmp` gives Tesseract scratch space during OCR without leaving data on a real disk. It is wiped on every pod restart.

### 2.6 Service (`service.yaml`)

```yaml
kind: Service
metadata:
  name: m-saude-api
spec:
  type: ClusterIP
  selector:
    app: m-saude-api    # matches the Deployment pod label
  ports:
    - name: http
      port: 80
      targetPort: http  # resolves to containerPort 8080
```

- Creates a stable internal DNS name: `m-saude-api.m-saude.svc.cluster.local`.
- Routes port 80 (cluster-internal) → port 8080 (container). External clients never see 8080 directly.
- `type: ClusterIP` makes it reachable only inside the cluster. An Ingress controller or load-balancer sits in front for external traffic.
- The `selector` links the Service to the pod using the same label (`app: m-saude-api`) set in the Deployment template.

### 2.7 NetworkPolicy (`networkpolicy.yaml`)

```yaml
kind: NetworkPolicy
metadata:
  name: m-saude-api-default-deny
spec:
  podSelector:
    matchLabels:
      app: m-saude-api
  policyTypes: [Ingress, Egress]
  ingress:
    - from:
        - namespaceSelector: {}   # any namespace in the cluster
      ports:
        - port: 8080
  egress:
    - to:
        - namespaceSelector: {}
      ports:
        - port: 443   # HTTPS (object storage, external APIs)
        - port: 53    # DNS (TCP)
        - port: 53    # DNS (UDP)
```

- Acts as a firewall around the pod.
- **Ingress**: only port 8080 is open; all other inbound traffic is dropped.
- **Egress**: the pod may only reach port 443 (outbound HTTPS for object storage or telemetry) and port 53 (DNS resolution). It cannot make arbitrary outbound connections.
- Without a NetworkPolicy, any pod in the cluster could talk to any other pod. This policy enforces least-privilege networking.

---

## 3. How Everything Connects at Runtime

```
 ┌──────────────────────────────────────── Namespace: m-saude ────────────────────────────────────────┐
 │                                                                                                      │
 │   ┌────────────┐   envFrom   ┌─────────────────────────────────────────────────────┐               │
 │   │  ConfigMap │ ──────────► │                    Pod (Deployment)                  │               │
 │   └────────────┘             │                                                      │               │
 │                              │  Container: m-saude-api:local                        │               │
 │   ┌────────────┐   envFrom   │  - Runs as UID 65532                                 │               │
 │   │   Secret   │ ──────────► │  - Read-only root filesystem                         │               │
 │   └────────────┘             │  - Listens on :8080                                  │               │
 │                              │  - /healthz → readiness + liveness probes            │               │
 │   ┌────────────┐   mount     │                                                      │               │
 │   │    PVC     │ ──────────► │  /var/lib/m-saude  (encrypted records, persisted)    │               │
 │   │  (20 GiB)  │             │  /tmp              (RAM disk, OCR scratch, ephemeral)│               │
 │   └────────────┘             └──────────────────────────┬──────────────────────────┘               │
 │                                                         │                                           │
 │   ┌────────────────────────┐     selector:              │                                           │
 │   │  Service (ClusterIP)   │ ◄──── app=m-saude-api ─────┘                                          │
 │   │  :80 → pod:8080        │                                                                        │
 │   └────────────┬───────────┘                                                                        │
 │                │ cluster DNS: m-saude-api.m-saude.svc.cluster.local                                 │
 │                │                                                                                    │
 │   ┌────────────▼───────────┐                                                                        │
 │   │  NetworkPolicy         │  inbound: port 8080 only                                               │
 │   │                        │  outbound: port 443 (HTTPS) + port 53 (DNS) only                       │
 │   └────────────────────────┘                                                                        │
 └──────────────────────────────────────────────────────────────────────────────────────────────────────┘

                 ▲
                 │  (Ingress controller or LoadBalancer — not in this repo, sits outside)
                 │
          External clients
          (mobile app, browser)
```

---

## 4. Apply Order

When deploying from scratch, apply manifests in this order because later objects reference earlier ones:

```bash
kubectl apply -f deploy/k8s/namespace.yaml        # 1. create the namespace first
kubectl apply -f deploy/k8s/configmap.yaml        # 2. non-secret config
kubectl apply -f deploy/k8s/secret.example.yaml   # 3. secrets (use real values, not the example)
kubectl apply -f deploy/k8s/pvc.yaml              # 4. storage claim
kubectl apply -f deploy/k8s/deployment.yaml       # 5. pod — references configmap, secret, pvc
kubectl apply -f deploy/k8s/service.yaml          # 6. cluster network endpoint
kubectl apply -f deploy/k8s/networkpolicy.yaml    # 7. firewall rules
```

Or apply the whole directory at once (Kubernetes handles ordering by object type):

```bash
kubectl apply -f deploy/k8s/
```

---

## 5. Local Development Flow

```
docker build -t m-saude-api:local .          # builds the 3-stage image
# load into your local cluster (kind / minikube):
kind load docker-image m-saude-api:local     # or: minikube image load m-saude-api:local

kubectl apply -f deploy/k8s/
kubectl -n m-saude get pods                  # check pod is Running
kubectl -n m-saude port-forward svc/m-saude-api 8080:80   # forward to localhost
curl http://localhost:8080/healthz           # should return 200
```

`imagePullPolicy: IfNotPresent` in the Deployment means the cluster uses the locally-loaded image and never tries to pull from a registry, which makes offline development work without any credentials.
