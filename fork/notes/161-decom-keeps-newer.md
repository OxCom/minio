# 161 — A moved version does not replace a newer copy

Date: 2026-12-14.

## What

- `erasureObjects.dataMovementSuperseded` (`cmd/erasure-object.go`)
  handles writes made by decommission or rebalance (`opts.DataMovement`).
  It reads the version with the same ID in the destination set; for an
  unversioned object that is `null`. If that version, or a delete
  marker, is newer than the moved one (`opts.MTime`), the write stops
  with `DataMovementOverwriteErr` carrying `errDataMovementSuperseded`.
- It is called in three places:
  - `putObject`, after the object's lock is taken and before
    `renameData`;
  - `CompleteMultipartUpload`, at the same point;
  - `DeleteObject`, for a moved delete marker.
- Decommission and rebalance count such a version as moved
  (`isDataMovementSuperseded`), so its source copy is deleted as for any
  moved version (`cmd/erasure-server-pool-decom.go`,
  `cmd/erasure-server-pool-rebalance.go`). Other overwrite errors are
  still skipped as before.
- `DataMovementOverwriteErr.Error()` names the cause when one is set.

## Why

Review 12 found this (F8), and a live run measured it:
`docs/minio-internals/write-read-path/decom-reverts-overwrite.md` in the
home knowledge base.

While a pool is being drained, a write skips it. An overwrite of a key
that the drain has not yet reached therefore lands in another pool, and
the old copy stays behind. When the drain reaches that copy, it writes
it to the pool that now holds the key. Nothing on the write path
compared the two copies. `xlMetaV2.AddVersion` replaces the version with
the same ID, which is `null` in an unversioned bucket. The old content
replaced the new.

Measured on aursu.15: all 100 overwrites made during a drain were
reverted, and the drain still reported "Complete". The same happens to a
null delete marker in a version-suspended bucket: the moved marker hid a
newer object.

## Alternatives rejected

- **Check in the decommission loop, before the move.** A client write
  could land between that check and the move. The check here runs under
  the lock that the client's write to this set also takes.
- **Make `xlMetaV2.AddVersion` keep the newer version** (the reviewer's
  proposal). The data of the moved copy is already renamed into place
  by then, so the data directory would be orphaned. The check also has
  to happen on every drive, and the drives decide on their own.
- **Leave the source copy when superseded** (the existing "ignore"
  path). The drain then counts a version left behind, and
  `checkAfterDecom` fails the decommission. That happened in the first
  live run of this change ("Draining(Failed)").

## Limits

- The comparison uses modification time. A moved copy and a client copy
  with the same time are not compared, and the move proceeds, as
  before.
- A moved delete marker is checked under `z.NewNSLock`, which is taken
  in pool 0. A client write to another pool is not serialised with it.
  Note 163 covers that lock.
- Versioned buckets were not affected: every version has its own ID.
- Keys reverted by earlier releases stay reverted.

## Tests

- `TestDecomKeepsNewerCopy` (`cmd/erasure-server-pool-decom-newer_test.go`)
  uses two pools with pool 0 marked as draining. Cases:
  - an unversioned overwrite;
  - a multipart object;
  - a first move with no newer copy;
  - a null delete marker in a version-suspended bucket.

  The two overwrites and the delete marker must keep the newer copy. The
  first move must land as before. On `master` the three overwrite cases
  fail, and the delete-marker case leaves the key unreadable.
- media-gw, go1.27.5:
  - `go vet ./cmd/`;
  - golangci-lint v2.15.0: 0 issues;
  - `go test -race` on the `Decom`, `Rebalance`, `Pool`, `PutObject`,
    `Multipart`, `DeleteObject`, `CopyObject` and `Erasure` tests: the
    first run passed. A later run failed in
    `TestAPIPutObjectStreamSigV4Handler/compressed` with 507. That test
    failed in the same way on `master` at the same time (48 failures on
    each). The cause was the build server: its containerd disk, which
    holds the containers' `/tmp`, was 100 % full (2.4 GB free of 250 GB,
    under MinIO's 1 % free-space floor). With `TMPDIR` on another disk,
    the test passes.
- Live: `fork/test/exploits/decom-overwrite-revert/`, run against
  aursu.15 and the branch (README). The review-12 bench was also run
  twice on the branch, with the same numbers.
