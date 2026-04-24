# Security And Compliance Notes

This project is designed to support HIPAA/GDPR controls, but code alone does not make a deployment compliant. Compliance also requires policies, contracts, infrastructure controls, monitoring, incident response, access reviews, and legal/privacy review.

## Implemented In This Starter

- Encryption at rest with AES-256-GCM for objects, metadata, and audit log lines.
- TLS enforcement hook for deployments behind an ingress or load balancer.
- Role-based access boundaries for patients, doctors, hospitals, admins, and external share-token access.
- Audit trail for every implemented read/write/share action.
- Data minimization by deriving patient identity from auth and limiting stored metadata.
- Time-limited share tokens with hashed token storage.
- Non-root container and read-only root filesystem in Kubernetes.
- OCR temp files use `0600` permissions; Kubernetes mounts `/tmp` as memory-backed `emptyDir`.

## Required Before Real PHI

- Use a real identity provider with short-lived JWTs, refresh-token controls, MFA, and device/session management.
- Use AWS KMS or an HSM-backed key hierarchy; rotate keys and separate tenant/patient encryption contexts.
- Store objects in S3 with SSE-KMS, bucket-level public access block, VPC endpoints, least-privilege IAM, and object access logging.
- Move metadata and consent records to a transactional database with migrations, backups, point-in-time restore, and row-level authorization strategy.
- Add malware scanning, file-type verification, OCR sandboxing, and content moderation for uploaded files.
- Add consent revocation, emergency access workflows, and break-glass auditing.
- Add retention/deletion workflows for GDPR rights and medical-record retention rules.
- Export audit events to immutable storage/SIEM and alert on anomalous access.
- Perform threat modeling, penetration testing, DPIA, BAA/DPA review, and disaster recovery testing.
