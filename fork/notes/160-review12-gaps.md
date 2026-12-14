# 160 — Three gaps in the aursu.16 fixes, found by review 12

Date: 2026-12-14.

## What

1. **The STS access token is redacted** (`internal/http/redact.go`).
   `WebIdentityAccessToken` is added to the secret query keys. The audit
   entry and the trace now show it as `*REDACTED*`, as they already do
   for `WebIdentityToken`.
2. **Lifecycle all-versions expiry waits for an unreadable pool**
   (`checkExpireAllVersions`, `cmd/erasure-server-pool.go`). If any pool
   holds the object without read quorum, the expiry returns
   `InsufficientWriteQuorum` and deletes nothing. A comment that said the
   caller "holds the write lock on object" now says which lock that is:
   `z.NewNSLock`, taken in pool 0.
3. **The checksum of an SSE-C part is found by its number**
   (`ObjectInfo.decryptChecksums`, `cmd/encryption-v1.go`). The part
   number is mapped to the part's position in `o.Parts` before
   `hash.ReadCheckSums` reads the stored list. A number that no part has
   gets no checksum.

## Why

An independent review of the aursu.16 pull requests (review 12) found all
three. The reviewer's PoC tests reproduced them on `master` `26f2414d2`.

1. Note 149 lists the query keys whose values are secrets.
   `AssumeRoleWithWebIdentity` also takes `WebIdentityAccessToken`
   (`cmd/sts-handlers.go`). The server sends it to the identity
   provider's UserInfo endpoint, so it is a live OAuth bearer token. A
   client that puts it in the URL query had it written to every audit
   sink and to `mc admin trace` in clear. Clients that send it in the
   POST body, as minio-go and the AWS SDKs do, were not affected: the
   audit entry records the URL query only.
2. `getPoolInfoExistingWithOpts` sorts the pools by modification time.
   A pool that sees the object but cannot read it has a zero time, so it
   sorts last. It is listed among the pools that hold the object, but
   the first readable pool is returned. Note 156 checked only that first
   pool. Take a key whose versions are split between two pools (written
   before note 152). If the pool with the newer version loses read
   quorum, the expiry judged the old version alone, and `deletePrefix`
   then removed both pools, the unreadable newer version included. The
   erasure set's own expiry check refuses to proceed on a read-quorum
   error for the same reason.
3. For objects without SSE-C, the part checksum is read from
   `o.Parts[i].Checksums` by number. For SSE-C, the server cannot decrypt
   the parts' checksums in `ToObjectInfo`, so it reads the stored list.
   `ReadCheckSums` takes the N-th entry, but the list is in part order.
   With parts 1, 3 and 5, `GET ?partNumber=3` with checksum mode got
   part 5's checksum, and part 5 got none. A client that validates the
   checksum then rejected a correct body. Note 158 fixed the byte range
   of such parts; this fixes their checksum.

## Alternatives rejected

- **For (2), lock the object on every pool**, which would also close the
  window between the check and the delete (review 12, F3). That window
  is a property of the upstream lock design and is shared by every
  `z.DeleteObject`. It is a separate decision, not part of this gap.
- **For (3), decrypt every part's checksum in `ToObjectInfo`.** The SSE-C
  key is only in the request headers, so `ToObjectInfo` cannot do it.

## Limits

- Audit records written earlier keep the access token. These tokens
  usually expire within minutes to hours.
- (2) only makes the expiry wait. It runs again on a later scanner cycle,
  once the pool is readable or healed.
- (3) changes nothing for objects whose part numbers are 1..N.

## Tests

- `TestRedactQuery` (`internal/http`) and `TestToEntryRedactsCredentials`
  (`internal/logger/message/audit`) have a case with both tokens in the
  query. Both fail on `master`.
- The `TestExpireAllVersionsRechecksLatest` subtest "other pool without
  read quorum" (`cmd/erasure-server-pool-expire_test.go`):
  - setup: an expired version in pool 0, and a newer version in pool 1;
    `xl.meta` is spoiled on pool 1 drives until that pool loses read
    quorum (5 of 16);
  - the expiry must return `InsufficientWriteQuorum`, keep the version in
    pool 0, and leave pool 1's intact drives as they are;
  - on `master` the expiry returns no error.
- `TestDecryptChecksumsSSECPartGaps`
  (`cmd/encryption-checksum-parts_test.go`): an SSE-C object with parts 1,
  3 and 5 and a CRC32 per part. Each part gets its own checksum, and
  parts 2, 4 and 6 get none. On `master`, part 3 gets part 5's checksum,
  part 5 gets none, and part 2 gets part 3's.
- media-gw, go1.27.5:
  - `go vet` on the changed packages;
  - `go test -race ./internal/http/ ./internal/logger/...`;
  - in `./cmd/`, the tests matching `Expire`, `Lifecycle`, `ILM`,
    `Checksum`, `Encrypt`, `SSE`, `Multipart`, `GetObject`,
    `HeadObject`, `Redact`, `Trace` and `Audit`;
  - golangci-lint v2.15.0: 0 issues.
- Live: `fork/test/exploits/sts-access-token-audit/`, run against
  aursu.15, `master` and the branch (README). (2) and (3) have no live
  exploit. A read-quorum loss on one pool needs drives spoiled under a
  running server. An SSE-C upload with gaps and checksums needs a client
  that sends both; the unit tests build both cases directly.
