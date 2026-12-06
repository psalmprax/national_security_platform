#!/bin/sh
# Idempotent MinIO bootstrap for production. The root credentials are used
# only by this short-lived job; application and backup services use separate
# identities with bucket-scoped policies.
set -eu
umask 077

: "${MINIO_INTERNAL_DNS:?MINIO_INTERNAL_DNS is required}"
: "${MINIO_ROOT_USER:?MINIO_ROOT_USER is required}"
: "${MINIO_ROOT_PASSWORD:?MINIO_ROOT_PASSWORD is required}"
: "${MINIO_APP_USER:?MINIO_APP_USER is required}"
: "${MINIO_APP_PASSWORD:?MINIO_APP_PASSWORD is required}"
: "${MINIO_BACKUP_USER:?MINIO_BACKUP_USER is required}"
: "${MINIO_BACKUP_PASSWORD:?MINIO_BACKUP_PASSWORD is required}"

ALIAS="nsp-production"
ENDPOINT="https://${MINIO_INTERNAL_DNS}:9000"
WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT HUP INT TERM

# Do not leak credentials into shell tracing or output.
set +x
echo "Waiting for TLS-enabled MinIO..."
attempt=0
until mc alias set "$ALIAS" "$ENDPOINT" "$MINIO_ROOT_USER" "$MINIO_ROOT_PASSWORD" --api S3v4 >/dev/null 2>&1 &&
      mc admin info "$ALIAS" >/dev/null 2>&1; do
  attempt=$((attempt + 1))
  if [ "$attempt" -ge 60 ]; then
    echo "MinIO did not become ready through the configured TLS endpoint." >&2
    exit 1
  fi
  sleep 2
done

# These are the only buckets provisioned by this bootstrap. Extend the list
# only after the data owner approves a new storage purpose.
BUCKETS="national-security-evidence alerts-media user-uploads documents evidence"
for bucket in $BUCKETS; do
  mc mb --ignore-existing "$ALIAS/$bucket" >/dev/null
done

cat > "$WORK_DIR/app-policy.json" <<'POLICY'
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": ["s3:ListBucket", "s3:GetBucketLocation", "s3:CreateBucket", "s3:ListBucketMultipartUploads"],
      "Resource": [
        "arn:aws:s3:::national-security-evidence",
        "arn:aws:s3:::alerts-media",
        "arn:aws:s3:::user-uploads",
        "arn:aws:s3:::documents",
        "arn:aws:s3:::evidence"
      ]
    },
    {
      "Effect": "Allow",
      "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload", "s3:ListMultipartUploadParts"],
      "Resource": [
        "arn:aws:s3:::national-security-evidence/*",
        "arn:aws:s3:::alerts-media/*",
        "arn:aws:s3:::user-uploads/*",
        "arn:aws:s3:::documents/*",
        "arn:aws:s3:::evidence/*"
      ]
    }
  ]
}
POLICY

cat > "$WORK_DIR/backup-policy.json" <<'POLICY'
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": ["s3:ListBucket", "s3:GetBucketLocation", "s3:ListBucketMultipartUploads"],
      "Resource": [
        "arn:aws:s3:::national-security-evidence",
        "arn:aws:s3:::alerts-media",
        "arn:aws:s3:::user-uploads",
        "arn:aws:s3:::documents",
        "arn:aws:s3:::evidence"
      ]
    },
    {
      "Effect": "Allow",
      "Action": ["s3:GetObject", "s3:ListMultipartUploadParts"],
      "Resource": [
        "arn:aws:s3:::national-security-evidence/*",
        "arn:aws:s3:::alerts-media/*",
        "arn:aws:s3:::user-uploads/*",
        "arn:aws:s3:::documents/*",
        "arn:aws:s3:::evidence/*"
      ]
    }
  ]
}
POLICY

# Versioned names make policy updates explicit; previous policy versions
# remain available until an operator has verified migration and detached them.
mc admin policy create "$ALIAS" nsp-application-v1 "$WORK_DIR/app-policy.json" >/dev/null 2>&1 ||
  mc admin policy info "$ALIAS" nsp-application-v1 >/dev/null
mc admin policy create "$ALIAS" nsp-backup-readonly-v1 "$WORK_DIR/backup-policy.json" >/dev/null 2>&1 ||
  mc admin policy info "$ALIAS" nsp-backup-readonly-v1 >/dev/null

if ! mc admin user info "$ALIAS" "$MINIO_APP_USER" >/dev/null 2>&1; then
  mc admin user add "$ALIAS" "$MINIO_APP_USER" "$MINIO_APP_PASSWORD" >/dev/null
fi
if ! mc admin user info "$ALIAS" "$MINIO_BACKUP_USER" >/dev/null 2>&1; then
  mc admin user add "$ALIAS" "$MINIO_BACKUP_USER" "$MINIO_BACKUP_PASSWORD" >/dev/null
fi

mc admin policy attach "$ALIAS" nsp-application-v1 --user "$MINIO_APP_USER" >/dev/null
mc admin policy attach "$ALIAS" nsp-backup-readonly-v1 --user "$MINIO_BACKUP_USER" >/dev/null

echo "MinIO buckets and restricted application/backup identities are ready."
