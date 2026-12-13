# 158 — GET and HEAD `?partNumber=N` return part N

Date: 2026-12-13.

## What

- `partNumberToRangeSpec` (`cmd/object-api-utils.go`) finds the part by
  its number. It used to take the N-th part stored in the object. When
  no part has that number, it returns no range.
- `checkPreconditions` (`cmd/object-handlers-common.go`) now also checks
  `partNumber=1` when the object has parts, as it already did for every
  other number. A missing part 1 gets `InvalidPartNumber` (416).

## Why

This is lead A018 from the AIStor release notes. In S3,
CompleteMultipartUpload accepts any ascending list of part numbers, so a
finished object can consist of parts 1, 3 and 5, or of parts 2 and 3.
This happens, for example, when a client numbers its parts by chunk
index and some chunks are retried under a new number or left out.

For `partNumber=N`, the precondition check looked for a part with
number N. The range code then counted N parts from the start of the
list. Every number that passed the check could therefore return another
part's bytes:

- object from parts 1, 3, 5: `partNumber=3` returned part 5;
- object from parts 2, 3: `partNumber=2` returned part 3;
- object from parts 2, 3: `partNumber=1` returned part 2. The check
  skips number 1, so it never asked whether part 1 exists.

The status was 206 and the `Content-Range` looked valid, so the client
got no sign of the error. Parallel downloaders that fetch an object part
by part would assemble wrong data. HEAD with `partNumber` uses the same
code for `Content-Length` and `Content-Range`, so it reported the wrong
size as well.

## Alternatives rejected

- **Leave `partNumber=1` as it was.** With the range fixed and no part
  1, the function returns no range, and the handler would then send the
  whole object with status 206. That is a wrong answer too. S3 returns
  `InvalidPartNumber` for any part number the object does not have.
- **Check every `partNumber > 0`, including objects without parts.** A
  plain PUT stores its data as part 1, so the only objects without parts
  are special cases. For them, `partNumber=1` serves the whole object,
  and this change keeps that behaviour.

## Limits

- Objects already written are unchanged; only the read path changes.
  Objects with part numbers 1..N and no gaps give the same answers as
  before.
- The precondition check is skipped, as before, for objects with a zero
  or Unix-epoch modification time. For such an object, a missing part
  number now gets the whole object, where it used to get the last stored
  part.
- The compressed-object path still starts with `firstPart = partNumber -
  1`. The value is overwritten as soon as a range exists, and a range
  exists for every part number that passes the check, so it is not
  changed here.

## Tests

- `TestPartNumberToRangeSpecByNumber`
  (`cmd/object-api-utils-partnumber_test.go`) uses parts 1, 3 and 5 of
  10, 20 and 30 bytes. Parts 1, 3 and 5 give their own ranges; parts 2,
  4 and 6 give none. On `master`, part 3 gets part 5's range and the
  missing numbers get ranges.
- `TestCheckPreconditionsPartOneMissing`: `partNumber=1` is refused with
  416 when the numbering starts at 2. It is accepted when part 1 exists,
  for a single-part object, and for an object without parts. On
  `master`, the case "numbering starts at 2" fails.
- media-gw, go1.27.5: `go build ./...`, `go vet ./cmd/`, the
  `partNumber`, precondition, GetObject and HeadObject tests in `./cmd/`;
  golangci-lint v2.15.0.
- Live: the exploit, aursu.15 against the branch (README).
