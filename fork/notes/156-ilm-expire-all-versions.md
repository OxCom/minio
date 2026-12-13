# 156 — Lifecycle "all versions" expiry re-checks the newest version

Date: 2026-12-13.

## What

`erasureServerPools.DeleteObject` (`cmd/erasure-server-pool.go`), for a
lifecycle expiry of all versions (`DeletePrefix` with
`Expiration.Expire`), first calls the new `checkExpireAllVersions`. It
finds the object's newest version across all pools
(`getPoolInfoExistingWithOpts`, sorted by mod time), evaluates the
bucket's lifecycle on it, and lets the delete go on only if the action is
still `DeleteAllVersionsAction` or `DelMarkerDeleteAllVersionsAction`.
Otherwise it answers `ObjectNotFound` and nothing is deleted; a version
without read quorum answers `InsufficientWriteQuorum`.

## Why

Lead A349 of the AIStor release notes, and a wider defect found while
reading it.

- The scanner evaluates lifecycle rules per erasure set, on the versions
  that one pool holds, and queues the expiry; a worker deletes later.
- An all-versions expiry reaches `erasureServerPools.DeleteObject` with
  `DeletePrefix`, which calls `z.deletePrefix(ctx, bucket, object)`. That
  passes only `DeletePrefix: true` to each pool: the `Expiration` and
  `DeletePrefixObject` options are dropped.
- Upstream `289223b6d` (2024-03-27, "expire ILM all versions verify quorum
  on action") added a re-check to `erasureObjects.DeleteObject`: read the
  current version and re-evaluate the rule before deleting. It runs only
  when `opts.Expiration.Expire` arrives there, and it never does. The
  re-check is dead on every deployment, one pool included.

Consequences, measured with `TestExpireAllVersionsRechecksLatest` on
`master` (real erasure object layers, 16 drives for one pool, 2 × 16 for
two pools):

- **One pool:** a version matching an all-versions rule, then a newer
  version that does not match (its tag removed): the expiry deletes both.
  In production this is the window between the scanner's evaluation and
  the worker's delete; a client that writes a new version in that window
  loses it, with every older version.
- **Two pools:** the matching old version in pool 1, a newer non-matching
  version in pool 2 (where releases before note 152 put overwrites): the
  expiry deletes both. The scanner of pool 1 sees only pool 1's versions,
  so this repeats on every scan, without any race.

## Alternatives rejected

- **Pass the options down so the erasure set's re-check runs.** It checks
  the versions of one pool: in the two-pool case pool 1's old version
  would still match, pool 1 would be emptied, and pool 2 refused; the
  object's history would be cut in half. The decision has to be taken on
  the newest version of the cluster, so it belongs in
  `erasureServerPools`.
- **Delete only in the pool the scanner saw.** Leaves the other pools'
  versions of an object the rule did expire.

## Limits

- `deletePrefix` still drops `DeletePrefixObject`, so the delete still
  fans out to every set and also removes keys nested under the object's
  name (`docs/minio-internals/write-read-path/object-force-delete-scope.md`
  in the knowledge base describes the same scope for force-delete). Not
  changed here.
- The check and the delete run under the object's write lock, so no write
  can slip between them; a version written after the check waits for the
  lock and survives.
- Versions deleted by earlier releases are not recoverable.
- Batch expire jobs (`cmd/batch-expire.go`) do not set
  `Expiration.Expire` and are not affected.

## Tests

- `TestExpireAllVersionsRechecksLatest`
  (`cmd/erasure-server-pool-expire_test.go`): "one pool" and "two pools"
  fail on `master` (all versions deleted) and pass here; "still matches"
  (the newest version matches the rule: everything is deleted) and
  "delete marker expires" (`DelMarkerExpiration`: the versions under an
  old delete marker are deleted) pass on both.
- media-gw, go1.27.5: `go build ./...`, `go vet ./cmd/`, `go test -race -run
  'Expire|Lifecycle|ILM|Scanner|Decom|Rebalance|DeleteObject|Pool|Transition|Batch'
  ./cmd/`, `go test -race ./internal/bucket/lifecycle/`; golangci-lint
  v2.15.0: 0 issues.
- No live exploit: lifecycle ages are whole days from the version's mod
  time and the server has no setting to shorten them. The test drives the
  same `DeleteObject` call the expiry worker makes
  (`applyExpiryOnNonTransitionedObjects`, `cmd/data-scanner.go`).
