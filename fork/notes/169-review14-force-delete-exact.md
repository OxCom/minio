# 169 — Force-delete of a name ending in "/" is checked on the name without it too

Date: 2026-12-14.

## What

`DeleteObjectHandler` (`cmd/object-handlers.go`): a force-delete
(`x-minio-force-delete`) of a name ending in `/`, such as `dir/`, now checks
`s3:DeleteObject` and `s3:ForceDeleteObject` on three resources:

- `dir/` itself, as before;
- `dir/*`, for the keys under it (note 166);
- `dir`, the name without the `/`. This check is new.

## Why

Review 14 (F1, home KB `workspace/minio-fork/review-14-verification.md`).
The force-delete of `dir/` runs `deletePrefix("dir/")`, which moves the whole
directory `<vol>/dir` to the trash. The object `dir` itself keeps its
`xl.meta` and data directories in that same directory, so it is removed with
every version. The checks covered only `dir/` and `dir/*`. Two policies let
the request through, although neither allows deleting `dir`:

- an `Allow` on `bucket/dir/*` only;
- a `Deny` on `dir` written as a wildcard, for example `bucket/di?`.
  `bucket/di?` matches neither `dir/` nor `dir/*`.

Confirmed by run on master `3c8a43841`: the object `dir` and both its
versions were gone. The case is upstream behaviour and was there in aursu.15;
note 166 left it open.

## Alternatives rejected

- **Keep the object `dir` when `dir/` is force-deleted** (skip its `xl.meta`
  and data directories in `xlStorage.Delete`). That changes what a prefix
  force-delete removes on disk and needs its own walk of the directory. It is
  a wider change than closing the permission gap.
- **Refuse a force-delete of a name ending in `/`.** `mc rm --force --purge`
  of a "folder" sends one. Root and users allowed both names keep that
  request.

## Limits

- As first written, the check on `dir` refused a user allowed `dir/*` only
  even when no object `dir` exists. Note 172 checks `dir` only when it
  exists.
- As in note 163: a `Deny` written on a deeper prefix (`bucket/a/b/*`) is
  still not seen by a force-delete of `a`.

## Tests

- `cmd/object-force-delete_test.go` (`TestIAMInternalIDPServerSuite`): the
  bucket holds `exact` (2 versions) and `exact/child`. A force-delete of
  `exact/` is refused for a user with an `Allow` on `exact/*` only, and for a
  user with a `Deny` on `exac?`; all 3 versions stay. Root's force-delete of
  `exact/` removes them. On master both refusals fail.
- `fork/test/exploits/force-delete-scope/e2e.sh`, case A7: `prefuser`
  (`pbkt/dir/*` only) force-deletes `pbkt/dir/` with `pbkt/dir` and
  `pbkt/dir/a` present. Results are in the README.
