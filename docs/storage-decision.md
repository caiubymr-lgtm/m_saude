# Storage Decision: S3, DuckDB, And Kubernetes

## Short Answer

Use S3 for encrypted exam objects. Do not use a writable DuckDB native database file on an S3-mounted filesystem for the operational health-record database.

## Why

AWS Mountpoint for Amazon S3 lets applications access S3 through file operations and is positioned for large-scale read-heavy workloads. AWS documents that Mountpoint supports basic operations, can list/read existing files and create new ones, but cannot modify existing files and does not support symbolic links or file locking. AWS recommends other file services such as FSx when full POSIX support is required. Source: [AWS S3 Mountpoint docs](https://docs.aws.amazon.com/AmazonS3/latest/userguide/mountpoint.html).

For Kubernetes, the Mountpoint for Amazon S3 CSI driver presents an S3 bucket as a volume, but AWS notes that it does not support all POSIX filesystem features, does not support Fargate, is not compatible with Windows container images, and supports only static provisioning. Source: [Amazon EKS S3 CSI docs](https://docs.aws.amazon.com/eks/latest/userguide/s3-csi.html).

DuckDB can read/write/glob files through the S3 API using `httpfs`, including Parquet/CSV style workloads. Source: [DuckDB S3 API support](https://duckdb.org/docs/current/core_extensions/httpfs/s3api.html). But DuckDB's native database concurrency model supports either one read-write process or multiple read-only processes, and DuckDB warns that writing the native database format from multiple processes is not supported. Source: [DuckDB concurrency docs](https://duckdb.org/docs/current/connect/concurrency.html).

That combination is risky for this app because a medical-record backend needs transactional metadata, revocable consent, audit indexes, concurrent API replicas, and predictable locking. An S3-mounted file interface is object storage semantics, not a database volume.

## Recommended Production Shape

- S3 bucket for original exam images and derived OCR artifacts.
- SSE-KMS with per-environment keys and encryption context.
- PostgreSQL/Aurora for records, consent, share tokens, audit indexes, revocation, and FHIR mapping metadata.
- DuckDB for offline analytics on de-identified exports, preferably Parquet/Iceberg in S3.
- Optional DuckLake with PostgreSQL catalog if DuckDB-based concurrent analytics becomes important.

## Where S3 Mounting Can Still Fit

- Batch OCR workers reading large object sets.
- ML/analytics jobs scanning de-identified files.
- Operational tools that create new objects and do not depend on POSIX locking, appends, or in-place modification.

For the API service itself, prefer direct S3 API access over mounted S3 paths.
