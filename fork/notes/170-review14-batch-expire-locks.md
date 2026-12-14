# 170 — A batch expiry locks the key in every pool and erasure set

Date: 2026-12-14.

## What

`z.DeleteObject` (`cmd/erasure-server-pool.go`) takes `lockOtherPools` (note
167) for an exact-object prefix delete (`DeletePrefix` and
`DeletePrefixObject`) in a user bucket too, not only for a lifecycle expiry
and a moved delete marker. In `z.DeleteObject` that is the batch expire job
(`cmd/batch-expire.go`). The drain and the rebalance delete their source
through the pool, not through `z`.

## Why

Review 14 (F2, home KB `workspace/minio-fork/review-14-verification.md`).
A batch expiry deletes every version of a key, as a lifecycle expiry does.
Without the lock in the key's own erasure set, it does not wait for a write
in progress there. That set is on another pool than pool 0, or in a
distributed setup on another set of pool 0. Between the move of the write's
data directory and the rename of its `xl.meta`, the delete removes the data
directory. The write then commits an `xl.meta` whose data is gone, and the
object cannot be read. Confirmed by run on master `3c8a43841`: the delete did
not wait for a lock held in pool 1.

The case is upstream behaviour. The review said #234 made it worse; it did
not. Before #234 a directory without `xl.meta` fell through to the recursive
delete, which removes the data directory as well.

## Alternatives rejected

- **Lock `.minio.sys` too** (`deleteConfig`, `delServerConfigHistory`).
  Those deletes would then wait for every pool. After a drain, a pool whose
  servers are switched off before the restart (note 163) would make config
  and IAM deletes hang for the lock timeout of 15 minutes. The server writes
  these files itself, and a delete racing a write of the same config file is
  not a client's write.
- **Set `Expiration.Expire` in the batch job.** That also runs the lifecycle
  re-check of the newest version, which a batch job does not want.

## Limits

- Deletes of config files in `.minio.sys` are not locked per pool.
- As note 163: after a drain, until the restart without the drained pool,
  a batch expiry fails after the lock timeout if that pool's servers are off.

## Tests

`cmd/delete-locks_test.go`:

- `TestBatchExpireWaitsForOtherPool`: two pools, the key on pool 1, its
  lock held. The batch delete fails and the key stays. A config delete in
  `.minio.sys` under the same conditions goes through. On master the batch
  delete goes through.
- `TestExpirySinglePoolWaitsForOtherSet`: one distributed pool with two sets
  on different nodes, the key in set 1, its lock held. Both the lifecycle
  and the batch delete fail. On master the batch delete does not wait.
