# 154 — Batch replicate from a remote source: filters select

Date: 2026-12-13.

## What

The object filter of a batch replicate job that pulls from a remote source
(`StartFromSource`, `cmd/batch-handlers.go`) moved from a closure into the
method `skipRemoteObject`, and its tag and metadata branches now return
the opposite of before: an object is copied only when one of the filter's
tags, or one of its metadata entries, matches. An object tag that does not
parse skips the object. The date filters are unchanged.

## Why

Lead A020 of the AIStor release notes. The closure is named `skip` and
returns true to leave an object out, but its tag and metadata branches
were written with the meaning of `selectObj` in `Start` (local source),
where true means "copy". The filter worked backwards: a job with the tag
filter `class=public` copied every object **except** the public ones, and
the same for metadata.

Measured on aursu.15 (`fork/test/exploits/batch-remote-filter/`): a remote
bucket with `public/a.txt` (tag `class=public`, `x-amz-meta-team: web`) and
`secret/b.txt` (tag `class=secret`, `x-amz-meta-team: payroll`). A job
filtered on `class=public` copied `secret/b.txt` only; a job filtered on
`x-amz-meta-team: web*` copied `secret/b.txt` only. An operator who uses a
filter to pull a public subset gets exactly the data the filter was meant
to keep out.

## Alternatives rejected

- **Flip the returns inside the closure.** The same change in fewer lines,
  but the closure cannot be tested without a remote server; the method can.
- **One filter function for both directions.** The local path works on
  `FileInfo` and reads tags from metadata, the remote one on `ObjectInfo`
  built from a listing; sharing them is a refactor beyond the fix.

## Limits

- Tags and metadata keep the local path's order: when a tag filter is set,
  the metadata filter is not consulted.
- Jobs run by earlier releases copied the wrong objects; nothing here
  removes them from the target.

## Tests

- `TestBatchReplicateRemoteFilterSelects`
  (`cmd/batch-replicate-filter_test.go`): seven objects against a tag
  filter, a metadata filter and no filter. With the closure body of
  `master` moved into the method unchanged, six of the seven fail.
- media-gw, go1.27.5: `go build ./...`, `go vet ./cmd/`, `go test -race -run
  Batch ./cmd/` ok; golangci-lint v2.15.0: 0 issues.
- Live: the exploit, aursu.15 against the branch (README).
