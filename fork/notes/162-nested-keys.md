# 162 — Objects nested under another object's name survive its delete and move

Date: 2026-12-14.

## What

1. **A delete of an exact object keeps the objects nested under its
   name.**
   - `DeleteOptions.KeepNested` (`cmd/storage-datatypes.go`, msgp
     regenerated). When the path is an object's directory (it holds
     `xl.meta`) and holds other directories, `xlStorage.Delete` moves
     only the object's own entries to the trash: `xl.meta` or `xl.json`,
     part files, and data directories (UUID names). The directories of
     nested objects stay.
   - `erasureObjects.deletePrefix` sets `KeepNested` when the caller
     passed `DeletePrefixObject` ("this is an exact object").
     `erasureServerPools.deletePrefix` now passes `DeletePrefixObject`
     on to every pool instead of dropping it, so an exact object is
     deleted in its hashed set of each pool, not by a fan-out over
     every set.
2. **The data-movement walk returns nested objects.**
   `WalkDirOptions.DescendObjects` (msgp regenerated), carried by
   `listPathRawOptions.descendObjects`. After `WalkDir` returns an
   object whose directory holds a non-data directory, it also walks
   that directory and skips the object's own entries there.
   Decommission (`listObjectsToDecommission`, also used by
   `checkAfterDecom`) and rebalance set it. Listings, the scanner and
   heal do not.

The callers that pass `DeletePrefixObject`, and now keep nested objects,
are:

- decommission and rebalance, deleting the source after a move;
- lifecycle expiry of all versions (`applyExpiryOnNonTransitionedObjects`);
- batch expire;
- deletes of config objects.

Force-delete (`x-minio-force-delete`) does not pass it. It still removes
the prefix and everything under it, in every set.

## Why

S3 allows an object `k` next to objects under `k/`, and MinIO accepts
both writes, in either order. On the drives, `k` is the directory
`<bucket>/k/` with `xl.meta`, and `k/child` is a directory inside it.
GET reads both. A listing shows `k` but not `k/child`: `WalkDir` returns
a directory with `xl.meta` as an object and never descends into it.

- Decommission walked the pool the same way, so `k/child` was never
  moved. After moving `k`, it deleted the source with `DeletePrefix`
  plus `DeletePrefixObject`, which reached `er.deletePrefix`. That moved
  the whole directory `<bucket>/k/` to the trash, `k/child` included.
  Measured on aursu.15: all 200 nested objects were lost, and the drain
  reported "Complete" (home KB
  `docs/minio-internals/write-read-path/decom-loses-nested-keys.md`).
- Lifecycle "expire all versions" of `foo` removed `foo/*` the same way,
  and also every `foo/*` in every other erasure set: `z.deletePrefix`
  dropped `DeletePrefixObject` and fanned out (review 12, F5). Batch
  expire of `k` did the same.

## Alternatives rejected

- **Refuse to write `k` next to `k/…`.** S3 allows it, and the objects
  already stored stay at risk.
- **Show nested objects in listings.** Every listing would read every
  object's directory, one extra directory read per object. Only data
  movement needs them, so only data movement pays that cost.
- **Delete the source version by version (`DeleteVersions`) instead of
  the directory.** That would change the move path for every object,
  leave free versions (tiering) behind, and fail `checkAfterDecom` on
  them. `KeepNested` changes nothing unless something is nested.
- **Decide "nested" from `xl.meta`'s data-directory list rather than
  from UUID names.** That needs `xl.meta` parsed on every drive during
  a delete. A nested object whose name is a UUID is the rare case left
  out (see Limits).

## Limits

- A nested object whose name, directly under the object, is a UUID is
  taken for a data directory: the walk skips it and the delete removes
  it, as before.
- On a cluster with mixed versions, a node without this change ignores
  both fields. Its drives are then walked and deleted as before. Do not
  drain a pool during a rolling upgrade.
- Decommission and rebalance read one directory more per object.
- The walk does not descend under an object stored as `xl.json` (the
  format of MinIO releases before 2020). Keys nested under such an
  object are not moved, and `checkAfterDecom` does not see them; the
  source delete keeps them on the drained pool. Review 13 (F8, home KB
  `workspace/minio-fork/review-13-verification.md`).
- A walk whose `BaseDir` is an object's name does not descend into it.
  Data movement walks only a bucket's root and the `config` and
  `buckets` directories of `.minio.sys`, so it does not meet this case.
- Objects lost by earlier releases are not restored.
- Rebalance was not measured live. The bench could not make it move
  anything: its pool 1 drives are directories on the build server's
  250 GB filesystem, so the pools already counted as balanced. Rebalance
  uses the same walk option and the same source delete as decommission,
  and both are covered by the unit tests below.

## Tests

- `TestDeleteObjectKeepsNestedKeys` (`cmd/nested-keys_test.go`): deleting
  `k` as an exact object keeps `k/child`, and deleting it as a prefix
  (force-delete) removes both. On `master` the exact-object case fails;
  the prefix case passes on both.
- `TestExpireAllVersionsKeepsNestedKeys`: lifecycle expiry of `foo`
  keeps `foo/important`. Fails on `master`.
- `TestDecommissionWalkFindsNestedKeys`: the decommission walk returns
  `k` and `k/child`, and `ListObjects` still returns only `k`. On
  `master` the walk returns only `k`.
- media-gw, go1.27.5:
  - golangci-lint v2.15.0: 0 issues;
  - `go test -race` on the `Nested`, `Decom`, `Rebalance`, `Pool`,
    `Delete`, `List`, `Walk`, `Metacache`, `Expire`, `Lifecycle`, `ILM`,
    `Batch`, `ForceDelete` and `Erasure` tests and the msgp round trips
    of both types.

  The tests ran with `TMPDIR` on the workspace disk: the build server's
  containerd disk was 100 % full, and every write in a test's temporary
  drives got "minimum free drive threshold".
- Live: `fork/test/exploits/decom-nested-keys/`, run against aursu.15
  and the branch (README).
