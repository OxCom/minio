# 151 — AccountInfo prefix usage is cached per bucket

Date: 2026-12-13.

## What

`loadPrefixUsageFromBackend` (`cmd/data-usage.go`) keeps one cached value
per bucket (`prefixUsageCache`, an `xsync.MapOf` from bucket name to a
`cachevalue.Cache`). The update function of each cache reads that bucket's
usage caches; the scratch `dataUsageCache` is now local to the update, not
shared between calls. TTL (30 s) and options (last good value, no wait) are
unchanged.

## Why

Lead A408 of the AIStor release notes. The admin AccountInfo API takes
`prefix-usage=true` and adds, per bucket the caller may use, the size of
each top-level prefix. The cache was one `cachevalue.Cache` initialised with
`InitOnce`: the update function captured the bucket of the **first** call
and kept refreshing that bucket until restart. Every later answer, for
every bucket and every caller, carried the first bucket's prefix names and
sizes.

Measured on aursu.15 (exploit `fork/test/exploits/prefix-usage-cache/`):
after root asked once, user `bob`, who may use only `bob-bucket`, received
`aaa-private`'s prefixes `payroll-2026` and `merger-plans` as the usage of
`bob-bucket`. Prefix names are often names of customers, projects or people.

## Alternatives rejected

- **Remove `prefix-usage`.** Neither `mc` nor the console sends it, but it
  is part of the admin API that other clients may use; a per-bucket cache
  keeps it correct for them (Alexander's decision D2, 2026-12-13).
- **No cache.** Each request would read one usage cache per erasure set per
  bucket the caller may use; on a large deployment that is many reads for
  one admin call.

## Limits

One cache entry stays per bucket ever asked for, also after the bucket is
deleted: a few hundred bytes each, bounded by the buckets created while the
process runs. A bucket deleted and created again under the same name
answers with the old bucket's prefixes for up to 30 s (the TTL).

## Tests

- `TestPrefixUsagePerBucket` (`cmd/data-usage-prefix_test.go`): two buckets
  with different prefixes in their usage caches; each must report its own.
  On `master` the second bucket reports the first one's prefix.
- media-gw, go1.27.5: `go build ./...`, `go vet ./cmd/`, `go test -race -run
  'TestPrefixUsagePerBucket|TestDataUsage|TestAccountInfo' ./cmd/`;
  golangci-lint v2.15.0: 0 issues.
- Live: the exploit, aursu.15 against the branch (README).
