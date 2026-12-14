# 164 — Data movement compares a multipart version with itself, and checks tiered versions

Date: 2026-12-14.

## What

1. **A moved multipart version is compared with the target's copy of
   the same version.** `CompleteMultipartUpload` passes the upload's
   version ID (`fi.VersionID`) to `dataMovementSuperseded`.
   Decommission and rebalance set the version ID on
   `NewMultipartUpload` only, so `opts.VersionID` was empty there and
   the check read the target's null version.
2. **A version whose data is in a remote tier is checked too.**
   - `er.DecomTieredObject` calls `dataMovementSuperseded` before it
     writes the metadata.
   - `z.DecomTieredObject` takes the object's lock in the other pools
     (`lockOtherPools`) under `z.NewNSLock`, as `z.DeleteObject` does
     for a moved delete marker: the check and the write must not
     interleave with a client write to the target set.
   - `decommissionPool` counts a superseded tiered version as moved, as
     it does for the other versions, so the source is deleted.

## Why

Note 161 stopped a move from replacing a newer copy written after the
drain began. Review 13 found two cases it left (home KB
`workspace/minio-fork/review-13-verification.md`, F2 and F9):

- **Multipart versions (a regression of note 161).** In a bucket with
  versioning suspended, a client overwrite during the drain lands on
  another pool as a null version. When decommission then moved an older
  multipart version with a UUID, the check compared it with that null
  version, found it newer, and counted the move as done. The source,
  and with it the UUID version, was deleted; the version was on no
  pool. aursu.15 kept it.
- **Tiered versions.** `DecomTieredObject` wrote the moved metadata with
  no check, so an older tiered copy replaced a newer client write, as
  note 161 describes for the other versions.

## Alternatives rejected

- **Pass `VersionID` to `CompleteMultipartUpload` in decommission and
  rebalance.** Two call sites instead of one, and any later caller can
  forget it. The upload already holds the version.
- **Lock only the target set in `er.DecomTieredObject`.** In a
  distributed setup the target set can sit on the lock servers of
  `z.NewNSLock`, and a second lock there waits for the first.
  `lockOtherPools` already decides which pools need a lock of their
  own.

## Limits

- Rebalance skips tiered versions, as before; only decommission moves
  them.
- The comparison uses modification time, as in note 161.
- No release carried the multipart regression: it was in `master`
  between #230 and this change only.

## Tests

- `TestDecomMultipartVersionKeepsItsID`
  (`cmd/erasure-server-pool-decom-newer_test.go`): a multipart UUID
  version on pool 0, versioning suspended, a newer null version written
  to pool 1 during the drain, then `decommissionPool`. Both versions
  must be on pool 1. On `master` the UUID version is gone.
- `TestDecomKeepsNewerCopy`, new case "tiered version": moving an older
  tiered version over a newer client write must return the superseded
  error and leave the newer copy. On `master` the tiered metadata
  replaces it.
- `go vet ./cmd`, golangci-lint, `go test -race` on the `Decom`,
  `Rebalance`, `Multipart` and `Pool` tests.
