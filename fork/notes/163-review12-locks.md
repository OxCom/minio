# 163 — Force-delete checks the prefix; expiry and moves lock every pool

Date: 2026-12-14.

## What

1. **Force-delete is authorised on `<object>/*` too** (F2,
   `DeleteObjectHandler`, `cmd/object-handlers.go`). For a name that does
   not end in `/`, `s3:DeleteObject` and `s3:ForceDeleteObject` are now
   also checked on the resource `<object>/*`. That covers:
   - a `Deny` on `<object>/*`;
   - an `Allow` on the single key `<object>`, which does not reach the
     keys under it.

   Either now refuses the request.
2. **Lifecycle expiry and moved delete markers lock the object in every
   pool** (F3, `erasureServerPools.DeleteObject` and the new
   `lockOtherPools`, `cmd/erasure-server-pool.go`). Two kinds of delete
   take, after `z.NewNSLock`, the object's lock in the other pools, in
   pool order:
   - a lifecycle all-versions expiry (`DeletePrefix` with
     `Expiration.Expire`);
   - a data-movement delete (a delete marker moved by decommission or
     rebalance).

## Why

Both were found by review 12. The reviewer's PoC tests reproduced them on
`master` `26f2414d2`.

1. Note 150 gave object force-delete its own action, but checked it only
   on the object name. A force-delete removes `<object>` and every key
   under `<object>/`. A policy that allowed `s3:*` on `bucket/*` and
   denied `bucket/protected/*` therefore still let a force-delete of
   `protected` remove `protected/secret`. Note 150 had rejected a check
   on the prefix as a *replacement* for the new action. As an addition,
   it closes the common way such a deny is written. The resource checked
   is `<object>/*`, not `<object>/`: the policy matcher runs the resource
   through `path.Clean` first, which turns `bucket/dir/` back into
   `bucket/dir`, so an `Allow` on that single key still matched. A first
   version of this change checked `<object>/`, and its test caught that.
2. `z.NewNSLock` is taken in pool 0. A write to another pool takes that
   pool's lock only. On a single node every pool has its own lock map;
   in a distributed setup a new pool usually runs on new servers, with
   lock servers of its own. Note 156 re-checks the newest version and
   then deletes every version. A write that landed in pool 1 between
   the two was deleted unseen, although the client had been told it
   succeeded. A delete marker moved by note 161 is checked against a
   newer copy under the same lock, so it has the same gap.

## Alternatives rejected

- **Lock every pool for every delete.** It costs one lock per pool on
  every delete. Ordinary deletes add a delete marker or remove one named
  version, and a write racing them has no ordering to lose.
- **Always lock pools 1..n.** Lock servers are shared per node. When
  pools share servers, the second lock on the same name waits for the
  first one, which we hold, until it times out. In that topology, a
  write to the other pool already needs one of those servers and waits
  for `z.NewNSLock`. So `lockOtherPools` locks a pool only when that
  pool's lockers outside pool 0's can grant a write lock on their own,
  using dsync's write quorum. On a single node it locks every pool.
- **For F2, also check every deeper prefix** (`a/b/*` under `a`). That
  needs the policy's resources walked against the prefix. Not done; see
  Limits.

## Limits

- F2: a `Deny` written on a deeper prefix (`bucket/a/b/*`) is still not
  seen by a force-delete of `a`. A force-delete of a name ending in `/`
  was checked on that name only, which let an `Allow` on the single key
  through; note 166 checks it like any other name.
- F3: in a distributed setup where a pool shares only a few lock servers
  with pool 0, fewer than its quorum, the pool is locked; with more, it
  is skipped, because its writes already wait for `z.NewNSLock`. A pool
  whose servers are down is locked with what answers, as any lock is.
- A pool that finished a decommission and whose servers are switched
  off before the restart that removes it is locked like any other:
  every lifecycle or batch expiry of all versions, every moved delete
  marker and every moved tiered version fails after the lock timeout
  until that restart. Review 13 (F6, home KB
  `workspace/minio-fork/review-13-verification.md`) and review 14 (F6,
  `review-14-verification.md`).
- A pool that shares fewer lock servers with the ones already held than
  its quorum is locked; with one of its own servers down it may not get
  the lock, and the operation fails until the server is back, although
  no write could take the lock either (F6).
- Force-delete of a prefix is not locked per pool. It removes keys in
  every erasure set, so no single object lock covers it.

## Tests

- `TestObjectForceDelete` (the IAM suite, four server types) has two new
  cases:
  - a user with `s3:*` and a deny on `protected/*` is refused a
    force-delete of `protected`, and `protected/secret` stays;
  - a user allowed only on the key `dir` is refused a force-delete of
    `dir`, and `dir/child` stays.

  On `master`, the first case fails in all four server types.
- `TestExpireAllVersionsWaitsForOtherPool`
  (`cmd/delete-locks_test.go`):
  - an expired version is in pool 1, and the test holds pool 1's lock on
    the object, as a write in progress would;
  - the expiry, given 2 s, must fail and keep the version;
  - once the lock is released, the expiry deletes it.

  On `master` the expiry deletes at once.
- media-gw, go1.27.5: `go vet ./cmd/`, golangci-lint v2.15.0: 0 issues,
  `go test -race` on the `Expire`, `Lifecycle`, `ILM`, `Decom`,
  `Rebalance`, `Pool`, `Delete`, `Lock`, `PutObject` and `Erasure` tests
  (`TMPDIR` on the workspace disk; see note 161).
- Live, F2: `fork/test/exploits/force-delete-scope/` with the new case
  A5 (a user with `s3:*` and a deny on `abkt/protected/*`). On aursu.15
  and on `master`, `protected/a` and `protected/b` are gone; on the
  branch the request gets Access Denied and both are kept (README).
- F3 has no live exploit. The race lasts a few milliseconds; the unit
  test makes it deterministic by holding the lock.
