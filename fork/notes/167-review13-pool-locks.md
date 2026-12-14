# 167 — The lock taken before an expiry or a moved delete marker covers every set, and does not wait for itself

Date: 2026-12-14.

## What

`lockOtherPools` (`cmd/erasure-server-pool.go`):

1. **Adds the lock servers of each set it locks to the ones it holds.**
   A later pool on the same servers is then seen as covered and not
   locked again.
2. **In a distributed setup also locks the object's set in pool 0**,
   when its lock servers are not those of pool 0's first set, where
   `z.NewNSLock` is taken. On a single node pool 0's sets share one lock
   map, so it still starts at pool 1.

`z.DeleteObject` calls it for an expiry of all versions or a moved
delete marker also when there is one pool, in a distributed setup.

## Why

Review 13, F4 and F5 (home KB
`workspace/minio-fork/review-13-verification.md`).

- **F4 (a regression of note 163).** With three or more pools, two of
  them after pool 0 on the same servers, the second was locked again
  with a new lock ID and waited for the first until the delete timeout
  (15 minutes). Every lifecycle expiry of all versions and every moved
  delete marker on such a cluster failed.
- **F5.** `z.NewNSLock` is taken on pool 0's **first** set. A write to
  another set of pool 0 takes that set's lock. When the two sets sit on
  different servers (a pool with more servers than the set size), an
  expiry of all versions did not wait for a write of the same key in
  progress there, and could delete the version being written. Note 163
  closed this for pools 1 and later only. Upstream has the same race.

## Alternatives rejected

- **Take `z.NewNSLock` on the object's set of pool 0 instead of the
  first set.** It is taken by many other callers, and their exclusion
  relies on it; changing it changes every z-level lock.
- **Lock pool 0's set without the lock-server check.** In the common
  layout every set spans every server, and the second lock would wait
  for `z.NewNSLock`.

## Limits

- Note 163's limits stay. Two found by review 13 (F6) are added there: a
  decommissioned pool switched off before its restart, and a pool
  partly on the held servers with one of its own servers down.

## Tests

- `TestLockOtherPoolsSharedLockServers` (`cmd/delete-locks_test.go`):
  three pools, pools 1 and 2 on the same lock servers; the lock must be
  taken at once. On `master` it times out.
- `TestLockOtherPoolsPool0OtherSet`: one and two pools, pool 0 with two
  sets on different servers; while a write holds the key's lock in set
  1 the lock must not be granted, and after the write it must be. On
  `master` it is granted at once.
- `TestExpireAllVersionsWaitsForOtherPool` unchanged and passing.
- `go vet ./cmd`, golangci-lint, `go test -race` on the `Lock`, `Delete`,
  `Expire`, `Decom`, `Rebalance` and `Pool` tests.
