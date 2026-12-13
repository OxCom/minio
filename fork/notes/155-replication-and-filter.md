# 155 — Replication And filter: every tag must match

Date: 2026-12-13.

## What

`Filter.TestTags` in `internal/bucket/replication/filter.go` now selects
an object only when it carries every tag of the rule's filter, each with
the filter's value. Before, one matching tag was enough.

## Why

Lead A146 of the AIStor release notes. A replication rule's `And` filter
combines its predicates: in S3 an object must meet all of them. The
replication code returned true on the first filter tag the object had,
so a rule for `env=prod` AND `class=public` also replicated objects tagged
`env=prod` and `class=secret`. Lifecycle filters in the same repository
(`internal/bucket/lifecycle/filter.go`, `TestTags`) already require all
tags; replication was the odd one out.

Replication copies data to another bucket, often another site with other
readers; a rule meant to send only the public production objects also sent
the secret ones.

## Alternatives rejected

- **Share one tag matcher with lifecycle.** The two packages keep their
  own `Filter` types and caches; the fix is the loop, a shared helper
  would touch lifecycle without need.

## Limits

- A single-tag filter (`Filter.Tag`) behaves as before: with one tag, all
  and any are the same.
- Objects replicated by earlier releases stay on the target.
- `TestTags` still fills its tag cache without a lock, as before; that is
  not changed here.

## Tests

- `TestFilterAndTagsAllMatch` (`internal/bucket/replication/filter_test.go`):
  an `And` filter with two tags against objects with both, both and more,
  one, one right and one wrong, none; a single-tag filter; no tag filter.
  On `master` "one tag only" and "one right, one wrong" fail.
- `TestReplicateAndFilter`: `FilterActionableRules` returns no rule for an
  object that meets the `And` filter in part. Fails on `master`.
- media-gw, go1.27.5: `go build ./...`, `go vet`, `go test -race
  ./internal/bucket/replication/` and `-run Replicat ./cmd/` ok;
  golangci-lint v2.15.0: 0 issues.
- Live: the exploit, aursu.15 against the branch (README).
