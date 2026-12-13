# 153 — Key rotation keeps tags, Expires and the version's time

Date: 2026-12-13.

## What

`BatchJobKeyRotateV1.KeyRotate` (`cmd/batch-rotate.go`) puts the version's
tags (`x-amz-tagging`) and `Expires` back into the metadata it writes, and
passes the version's own modification time (`MTime`) to the metadata-only
`CopyObject`. Only the sealed encryption key changes.

## Why

Leads A298 and A297 of the AIStor release notes.

- **A298.** `KeyRotate` writes `oi.UserDefined` as the version's whole
  metadata (metadata-only copy, `cmd/erasure-object.go`, `fi.Metadata =
  srcInfo.UserDefined`). `UserDefined` comes from `ToObjectInfo`, which
  strips `x-amz-tagging` and `expires` (`cleanMetadata`) because they live
  in `UserTags` and `Expires`. Every rotated version lost its tags and
  `Expires`. Tags drive lifecycle filters, replication filters and
  tag-based policies.
- **A297.** No `MTime` was passed, and the metadata-only copy sets the mod
  time to now when `MTime` is zero. Versions are ordered by mod time, so a
  rotated older version rose above newer ones. When the newest version was
  a delete marker, the rotation made the deleted object readable again.

Measured on aursu.15 (`fork/test/exploits/key-rotate-metadata/`): an
SSE-S3 object with a tag and `Expires`, deleted (a marker on top), then one
keyrotate batch job over the bucket: the tag and `Expires` were gone, the
version's Last-Modified moved to the job's time, it was listed above the
delete marker, and `GET` returned the deleted object.

## Alternatives rejected

- **Stop `cleanMetadata` from stripping tags and Expires.** It feeds every
  `ObjectInfo`; S3 responses and copies rely on those keys being absent
  from `UserDefined`.
- **Preserve them inside the metadata-only `CopyObject`.** That path also
  serves the S3 CopyObject with `REPLACE`, where the client sets the new
  metadata; the rotation is the one caller that wants the old metadata
  kept, so the fix belongs there.

## Limits

- `Expires` is written back in the HTTP date format (`http.TimeFormat`),
  the format MinIO answers with; a client that stored another valid date
  format gets the same time in that format.
- Versions rotated by earlier releases keep the lost tags, `Expires` and
  mod time. A deleted object that came back through a rotation stays
  readable until it is deleted again.

## Tests

- `TestKeyRotateKeepsVersion` (`cmd/batch-rotate_test.go`): an SSE-S3
  version with tags and `Expires` under a delete marker, rotated with
  `KeyRotate`; the sealed key must change and tags, `Expires`, mod time and
  the delete marker on top must stay. On `master` all four checks fail.
  `putSSES3` in `cmd/s3-zip-index-encryption_test.go` became a wrapper of
  `putSSES3Meta`, which takes metadata and options.
- media-gw, go1.27.5: `go build ./...`, `go vet ./cmd/`, `go test -race -run
  'TestKeyRotate|TestZipIndex|Batch|Encrypt|SSE|CopyObject|KMS' ./cmd/` ok;
  golangci-lint v2.15.0: 0 issues.
- Live: the exploit, aursu.15 against the branch (README).
