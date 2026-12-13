# 150 — object force-delete needs its own permission

Date: 2026-12-13.

## What

`DeleteObjectHandler` (`cmd/object-handlers.go`), for a request with
`x-minio-force-delete: true` (`opts.DeletePrefix`):

1. **A `versionId` is refused** with 400 `InvalidArgument`: the request
   removes every version, so a version ID would be silently ignored.
2. **The caller needs `s3:ForceDeleteObject`** on the object name, on top of
   the `s3:DeleteObject` already checked. The action is new in
   aursu/minio-pkg `v3.1.3-aursu.2` (its note 02); `go.mod` replaces
   `github.com/minio/pkg/v3` with that tag.

Requests without the header are unchanged.

## Why

Lead A404 of the AIStor release notes, measured on aursu.15 (home KB article
`write-read-path/object-force-delete-scope.md`, exploit
`fork/test/exploits/force-delete-scope/`). The header makes the server delete
`<object>` and everything under `<object>/`, every version, in every pool
(`deletePrefix`). It was authorized as `s3:DeleteObject` on the name alone:

- a user denied `s3:DeleteObjectVersion` erased all versions of a key;
- a user denied `s3:DeleteObject` on `<bucket>/protected/*` erased the whole
  prefix by force-deleting `protected`, in versioned and unversioned
  buckets;
- a client sending a `versionId` with the header (root here) lost all
  versions, not the one named.

## Alternatives rejected

- **Require `s3:DeleteObjectVersion` in versioned buckets.** Closes the
  first case only: a prefix deny is bypassed in any bucket.
- **Also check `s3:DeleteObject` on `<object>/`.** Catches denies written
  as `<prefix>/*`, not one on a single deeper key; only a walk of every key
  under the prefix would, a listing per request.
- **Only refuse `versionId`.** Leaves both bypasses.
- **Reuse `s3:ForceDeleteBucket`.** A bucket action; granting it on object
  resources would widen existing bucket grants.

## Who is affected

- `mc rm --force --purge <key>` is the only client that sends the header;
  the console does not.
- Root, and policies with `s3:*` (built-in `readwrite`, `consoleAdmin`),
  keep it.
- Custom policies that list actions need `s3:ForceDeleteObject` added for
  users who should force-delete. The release text says so.
- Bucket policies (anonymous access) that grant `s3:DeleteObject` no longer
  allow an anonymous force-delete (read in the code: the anonymous path of
  `checkRequestAuthType` evaluates the bucket policy for the new action; not
  measured).

## Tests

- `TestObjectForceDelete` in the IAM suite (`cmd/object-force-delete_test.go`,
  run by `TestIAMInternalIDPServerSuite`, every server type): a user with
  `s3:DeleteObject` and `s3:DeleteObjectVersion` but not the new action is
  refused on a key and on a prefix, versions kept; a user with the action
  and a deny on `keep*` is refused on `keep`; a `versionId` with the header
  gets `InvalidArgument`; the allowed user and root succeed.
- On `master` with the new pkg and the test but without the handler change,
  it fails on its first check in every server type ("force-delete without
  s3:ForceDeleteObject: got "", want AccessDenied").
- media-gw, go1.27.5: `go build ./...`, `go vet ./cmd/`,
  `TestIAMInternalIDPServerSuite`, `TestAPIDeleteObjectHandler`,
  `TestDeleteObject*` pass; golangci-lint v2.15.0: 0 issues. The first run
  found the new refusal answering `XMinioAdminInvalidArgument` (the error the
  object-lock refusal beside it uses); it now answers the S3 code.
- Live: `fork/test/exploits/force-delete-scope/e2e.sh`, aursu.15 against the
  branch (README).
