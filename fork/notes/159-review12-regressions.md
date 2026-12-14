# 159 — Two regressions of #217 and #225, found by review 12

Date: 2026-12-14.

## What

1. **Force-delete of a name ending in `/`** (`DeleteObjectHandler`,
   `cmd/object-handlers.go`). The refusal of a `versionId` added by note
   150 now checks the request's own `versionId` parameter, not
   `opts.VersionID`.
2. **`partNumber` on an object without a modification time**
   (`checkPreconditions`, `cmd/object-handlers-common.go`). The part-number
   check now runs before the early return for a zero or Unix-epoch
   modification time.
3. **A part number no part has** (`NewGetObjectReader`,
   `cmd/object-api-utils.go`). When `partNumberToRangeSpec` finds no part
   in a non-empty object with parts, the reader returns `errInvalidRange`
   (416).

## Why

An independent review of the aursu.16 pull requests (review 12) found
both regressions. The reviewer's PoC tests reproduced them on `master`
`26f2414d2`.

1. `delOpts` gives a name ending in `/` the `null` version ID when the
   request names none (`cmd/object-api-options.go`, "For directory
   objects, delete `null` version permanently"). The check of note 150
   saw that ID and answered 400 `InvalidArgument` to every force-delete
   of `prefix/`, root's included. aursu.15 deleted the prefix.
2. `checkPreconditions` returns early for an object whose modification
   time is zero or the Unix epoch, which skipped the part-number check.
   Before note 158, `partNumberToRangeSpec` then gave the last part's
   range, which is wrong. After note 158 it gives no range, and the
   handler sent the whole object with 206 and no `Content-Range`. The
   bug reaches HEAD as well, which builds its headers from the same
   range.
3. Without a range, the compressed path of `NewGetObjectReader` keeps
   `firstPart = partNumber - 1` as an index into `oi.Parts`. For an
   encrypted and compressed object, the decrypter then indexed past the
   end and panicked. The panic was recovered in the handler: the client
   got 500, and the log got a stack trace. Note 158 opened this path.

## Alternatives rejected

- **Do not give `null` to `prefix/` in `delOpts` when `DeletePrefix` is
  set** (the reviewer's proposal). It also changes the version ID that
  the sweeper and replication see for a force-delete of `prefix/`. The
  handler's own check is the narrower change.
- **Only the guard in `NewGetObjectReader`.** HEAD does not call the
  reader, so HEAD would still report the whole object.
- **Only the reordering.** Other callers of `NewGetObjectReader` pass a
  part number without the precondition check, for example the
  replication proxy. The guard keeps them out of the index path.

## Limits

- A `versionId` sent together with the header is refused as before,
  `versionId=null` included.
- For an object without a modification time, the ETag and date
  conditions are still not evaluated; only the part number is.
- The replication proxy path passes an `ObjectInfo` without parts. The
  guard does not apply to it, so it behaves as before.

## Tests

- `TestObjectForceDelete` (the IAM suite, every server type): root
  force-deletes `trail/`, and the prefix is empty afterwards. On `master`
  this fails in all four server types with `InvalidArgument`.
- `TestCheckPreconditionsPartNumberWithoutModTime`
  (`cmd/object-api-utils-partnumber_test.go`) uses a zero and an epoch
  modification time with parts 1 and 3. Parts 2 and 5 are refused with
  416; parts 1 and 3 pass. On `master`, part 2 is not refused.
- `TestNewGetObjectReaderMissingPart`: a compressed object, and an
  encrypted and compressed one, each with parts 1 and 3. Parts 2 and 5
  return `errInvalidRange`, and part 3 returns no error. On `master`,
  all four missing-part cases return no error.
- media-gw, go1.27.5:
  - `go vet ./cmd/`;
  - the `PartNumber`, `Precondition`, `GetObject`, `HeadObject`,
    `DeleteObject`, `RangeSpec`, `CompressedOffsets`, `Encrypt` and `SSE`
    tests in `./cmd/`;
  - golangci-lint v2.15.0: 0 issues.
- No live exploit. aursu.15 does not have either bug: both came with
  #217 and #225, which are not released. The IAM suite test sends the
  request through HTTP to a running server, in four server types. A
  plain S3 client cannot give an object a zero or epoch modification
  time; only paths that pass the source time on, such as replication,
  can.
