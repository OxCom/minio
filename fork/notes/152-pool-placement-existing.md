# 152 — An overwrite stays in the pool that holds the key

Date: 2026-12-13.

## What

`getPoolIdx` (`cmd/erasure-server-pool.go`), which `PutObject`,
`NewMultipartUpload` and single-pool `PutObjectPart` call, now keeps the
pool where the key was found. Only a key found in no pool goes to
`getAvailablePoolIdx`, the free-space-weighted pick. For a key found with a
readable latest version, the new `poolHasSpaceFor` checks that pool's erasure
set with `hasSpaceFor`, the rule `getServerPoolsAvailableSpace` applies to
every pool; if the set has no room, the write fails with the usual
`errDiskFull` (HTTP 507 `XMinioStorageFull`).

## Why

Own finding N1, measured as M1 of the aursu.16 plan
(`docs/minio-internals/write-read-path/multi-pool-overwrite-placement.md` in
the knowledge base). Upstream `83b2ad418` (minio/minio #21115, 2025-07-19)
wanted the free-space check for existing keys too and wrote the condition
`isErrObjectNotFound(err) || pinfo.Err == nil`. When the key exists, that
throws the found pool away and picks a pool at random. On a deployment with
two or more pools:

- versions of one key spread over the pools: 20 PUTs on aursu.15 left 11
  versions in pool 1 and 9 in pool 2;
- an unversioned key keeps a stale copy in the old pool, hidden only while
  the nodes' clocks agree;
- `mc rm` (multi-object DELETE, run in every pool in parallel) writes one
  delete marker per pool, so removing the marker a client sees does not
  bring the object back;
- lifecycle rules that count versions are evaluated per pool and see only a
  part of the versions.

Single-pool deployments are not affected, and their behaviour does not
change: with one pool the pick and the new check apply the same test.

## Alternatives rejected

- **Revert to the pre-`83b2ad418` condition.** An existing key would stay in
  its pool, but with no space check at all: a write to a full set would
  start and fail on the drives instead of answering 507 up front.
- **`getAvailablePoolIdx` limited to the found pool.** It also applies
  `FilterMaxUsed` (the 85 % "fill other pools first" preference). With one
  candidate that filter does nothing, but the intent would read wrong; the
  hard check is `hasSpaceFor`, so the new helper calls that directly.
- **Move the key to a pool with room and delete it from the old one.** A new
  write path with its own failure modes, for a case (one set full while
  another pool has room) that rebalance or decommission is meant for.

## Limits

- A key whose set is full now gets 507 even when another pool has room;
  before, the write went to the other pool and split the key. Free space or
  rebalance the full pool.
- Keys already split by earlier releases stay split; nothing gathers them.
  New writes go to the pool that holds the newest version.
- A key whose latest version is a delete marker, or which a pool can see
  but not read with quorum, kept its pool before this change and still
  does, without the space check; that path is unchanged.

## Tests

- `TestPutExistingObjectKeepsPool`
  (`cmd/erasure-server-pool-placement_test.go`): two pools of equal free
  space, 20 writes of one key, versioned and unversioned; the key must be
  held by one pool. On `master`: versioned `[12 8]`, unversioned `[1 1]`,
  both fail.
- media-gw, go1.27.5: `go build ./...`, `go vet ./cmd/`, `go test -race -run
  'Pool|Decom|Rebalance|PutObject|Multipart|CopyObject|DeleteObject|Erasure'
  ./cmd/` (125 s, ok); golangci-lint v2.15.0: 0 issues.
- Live: `fork/test/exploits/pool-placement/`, aursu.15 against the branch:
  the key in both pools, two delete markers and a failed undelete before;
  one pool, one marker and the object back after (README).
