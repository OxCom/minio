# 172 — Force-delete of "name/" needs rights on "name" only when that object is there

Date: 2026-12-14.

## What

`DeleteObjectHandler` (`cmd/object-handlers.go`): a force-delete of a name
ending in `/`, such as `dir/`, checks `s3:DeleteObject` and
`s3:ForceDeleteObject` on `dir` only when the bucket holds an object `dir`.
That covers any version of it, a delete marker included. A new helper,
`objectThere`, makes the check with `GetObjectInfo`. Any error other than
"not found" counts as "there", so in doubt the request is refused.

## Why

Note 169 added the check on `dir` for every force-delete of `dir/`. That
refused a request it had no reason to refuse:

- A user allowed only `bucket/dir/*` could not force-delete `dir/` even
  with no object `dir` in the bucket. This is `mc rm --force --purge` of a
  "folder", which worked in aursu.15 and before note 169.
- The deletion then removes only keys under `dir/`, which the user is
  allowed to delete.

The object `dir` is at risk only when it exists: its `xl.meta` and data
directories are in the directory the request removes.

## Alternatives rejected

- **Keep the object `dir` when `dir/` is force-deleted.** As in note 169,
  that changes what a prefix force-delete removes on disk.
- **List the bucket for `dir`.** `GetObjectInfo` reads the same `xl.meta`
  the delete would remove, and it is cheaper than a listing.

## Limits

- **A short race.** An object `dir` written by someone else between the
  check and the delete is removed with the keys under `dir/`. That needs a
  write of `dir` during the force-delete itself.
- **The response tells whether `dir` exists.** A user allowed `dir/*` but
  not `dir` gets 403 when the object `dir` is there and success when it is
  not.

## Tests

- `cmd/object-force-delete_test.go` (`TestIAMInternalIDPServerSuite`):
  - With `pre/a` and `pre/b` and no object `pre`, a user allowed `pre/*`
    force-deletes `pre/`. On master (note 169) this is refused.
  - With `marked` under a delete marker and `marked/a`, the same user's
    force-delete of `marked/` is refused, and the version and the marker
    both stay.
  - The note 169 cases are unchanged.
- `fork/test/exploits/force-delete-scope/e2e.sh`, case A7b: `prefuser`
  force-deletes `pbkt/pre/` when there is no object `pbkt/pre`. Results are
  in the README.
