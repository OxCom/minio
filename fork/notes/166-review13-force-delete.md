# 166 — Force-delete of a name ending in "/" is checked on the keys under it; the audit names the key

Date: 2026-12-14.

## What

In `DeleteObjectHandler`, for a force-delete:

1. **Every name is checked on `<name>/*`**, with any trailing `/`
   removed first. `dir` and `dir/` are both checked on `dir/*` for
   `s3:DeleteObject` and `s3:ForceDeleteObject`.
2. **The audit entry keeps the request's name.** `checkRequestAuthType`
   writes the resource it checks into the request info the audit entry
   is built from. After each extra check the handler puts the
   request's own name back.

## Why

Review 13, F3 and F7 (home KB
`workspace/minio-fork/review-13-verification.md`).

- **F3.** Note 163 skipped the `<name>/*` check for names ending in
  `/`. The checks that remain run on `bucket/dir/`, which the policy
  matcher cleans to `bucket/dir`. A user allowed delete and force-delete
  on the single key `bucket/dir` could send `DELETE /bucket/dir/` with
  `x-minio-force-delete` and remove every key under `dir/`. That is the
  case note 163 fixes for `dir`.
- **F7.** Since note 163, every force-delete was logged with the object
  `<key>/*` instead of `<key>`, whether it was refused or done.

## Alternatives rejected

- **Make `checkRequestAuthType` restore the name itself.** Every other
  caller passes the request's own name and wants it recorded; one
  caller checking a second resource is the exception.
- **Refuse force-delete of names ending in `/`.** Root and users allowed
  on `dir/*` use it to remove a prefix (`TestObjectForceDelete`
  "trail/").

## Limits

- As in note 163, a `Deny` on a deeper prefix (`bucket/a/b/*`) is not
  seen by a force-delete of `a`.

## Tests

- `TestObjectForceDelete` (IAM suite, four server types), new cases:
  - the user allowed on the single key `dir` is refused a force-delete
    of `dir/`, and `dir/child` stays. Fails on `master`;
  - a root force-delete of `audited` is audited (test webhook) with the
    object `audited`. Fails on `master` (`audited/*`).
- Live: `fork/test/exploits/force-delete-scope/e2e.sh`, case A6.
- `go vet ./cmd`, golangci-lint, the IAM suites with `-race`.
