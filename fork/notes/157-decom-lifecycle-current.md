# 157 — Decommission and rebalance use the lifecycle as it is now

Date: 2026-12-13.

## What

Decommission (`decommissionPool`, `checkAfterDecom`) and rebalance
(`rebalanceBucket`) decide whether lifecycle expires a version with the
new `evalLifecycleOnMove` (`cmd/erasure-server-pool-decom.go`), which reads
the bucket's lifecycle, versioning, object-lock and replication
configuration at the moment of the decision. Before, each read them once
when it started on a bucket and kept that copy for the whole bucket. The
snapshot reads that served only this decision are gone; decommission still
reads the replication configuration once for its delete-marker shortcut.
If a configuration cannot be read, the version is moved.

## Why

Lead A024 of the AIStor release notes. A version that lifecycle expires is
not moved: decommission counts it as done and queues the expiry, and once
every version of the object is counted, the object is deleted from the
pool being drained. Rebalance does the same. With the configuration read
once per bucket, a rule removed or narrowed during the run still expired
versions it no longer covers; they were neither moved nor kept. The
expiry worker re-checks the current rule and refuses, but the source copy
is deleted anyway, and the drained pool is then removed.

A decommission of a large bucket runs for hours or days, and changing a
lifecycle rule meanwhile (because it was found too broad, for example) is
an ordinary administrative step.

Measured on aursu.15 (`fork/test/exploits/decom-lifecycle-snapshot/`): two
pools, 3000 objects under `a/` and 2000 under `z/`, a rule expiring `z/`
(a date in the past), decommission of pool 1 started and the rule removed
one to two seconds later. Two runs: 987 and 985 of the 2000 `z/` objects
left, the ones pool 1 held dropped. Controls on an earlier layout of the
bench (4000 objects): without the rule, or with the rule removed before
the start, all 4000 kept.

## Alternatives rejected

- **Refresh the snapshot every N objects or seconds.** Still a window, and
  more code than a per-version read: the configuration lives in memory in
  `globalBucketMetadataSys`, so each read is a map lookup under a read
  lock.
- **Stop expiring during decommission and move everything.** Moves data
  lifecycle has expired, and the expiry would then have to run again on
  the new pool; upstream chose to expire on the way.

## Limits

- Versions evaluated while the old rule was still in force are expired by
  it, as before; only later decisions see the change.
- Earlier, a failure to read a configuration at the start of a bucket
  stopped the bucket with an error; now that failure moves the version.
- Data dropped by earlier runs is not recoverable.

## Tests

- `TestEvalLifecycleOnMoveReadsCurrentConfig`
  (`cmd/erasure-server-pool-decom-lifecycle_test.go`): with a rule that
  expires everything the helper reports a delete; after the rule is
  removed from the bucket metadata it reports no action; `.minio.sys`
  never expires. The helper is new, so there is no `master` run of this
  test; the live exploit is the before and after.
- media-gw, go1.27.5: `go build ./...`, `go vet ./cmd/`, `go test -race -run
  'Decom|Rebalance|Pool|Lifecycle|EvalLifecycle|Expire|ILM' ./cmd/` ok;
  golangci-lint v2.15.0: 0 issues.
- Live: the exploit, aursu.15 against the branch (README).
