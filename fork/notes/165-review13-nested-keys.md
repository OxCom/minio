# 165 — An exact-object delete keeps nested keys where the object is not

Date: 2026-12-14.

## What

`xlStorage.deleteObjectKeepNested` keeps nested directories whenever
the path holds one, whether or not it also holds `xl.meta` or
`xl.json`. It trashes the other entries (the object's own, if there)
and leaves the directories of nested objects. With nothing nested it
returns false and the caller deletes the directory, as before.

## Why

Note 162 made an exact-object delete keep `k/child` under `k`, but only
in a directory that held `xl.meta`. Review 13 (F1, home KB
`workspace/minio-fork/review-13-verification.md`) found the cases where
the directory holds nested objects only:

- `z.deletePrefix` sends the exact-object delete to the hashed set of
  every pool. With `foo` in pool 0 and `foo/important` in pool 1 (with
  one set per pool they always share the set), pool 1's
  `<bucket>/foo/` holds only `important/`. Lifecycle expiry of all
  versions of `foo` deleted it there.
- A second exact-object delete of `k` after the first had left only
  `k/child/` deleted it.

aursu.15 deleted these keys too (in every set of every pool), so this
is not a regression; note 162 claimed lifecycle expiry keeps them.

## Alternatives rejected

- **Send the exact-object delete only to the pools that hold the
  object.** The caller would need a read on every pool first, under
  the lock, and a pool without read quorum would have to fail the
  delete anyway. Keeping nested directories on the drive is local and
  needs no read.
- **Leave a directory without `xl.meta` untouched.** Stale entries of
  the object (data directories left by an interrupted write) would
  stay. They are removed now, nested directories kept.

## Limits

- As in note 162: a nested object whose name directly under the object
  is a UUID is taken for a data directory and removed.
- Keys lost by earlier releases are not restored.
- When nothing is nested, the object's directory is moved to the trash as
  a whole. A nested key written between the read of the directory and
  that move goes with it. The window is between two system calls, and the
  case is upstream behaviour. Moving each entry on its own and then
  removing the empty directory would close it, at the cost of more renames
  on every expiry and drain. Review 14 (F4, home KB
  `workspace/minio-fork/review-14-verification.md`).

## Tests

- `TestExpireAllVersionsKeepsNestedKeysInOtherPool`
  (`cmd/nested-keys_test.go`): `foo` in pool 0 expired with all its
  versions, `foo/important` in pool 1 must stay. Fails on `master`.
- `TestDeleteObjectKeepsNestedKeys`, new case "exact object deleted
  again": two exact-object deletes of `k` must keep `k/child`. Fails on
  `master`.
- `go vet ./cmd`, golangci-lint, `go test -race` on the `Nested`,
  `Decom`, `Rebalance`, `Delete` and `Expire` tests.
