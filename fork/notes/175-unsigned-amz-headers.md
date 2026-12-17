# 175 — Unsigned x-amz-* headers are refused (CVE-2026-97731, CVE-2026-122267)

Date: 2026-12-17.

## What

A signature V4 request whose `x-amz-*` headers are not all named in its
signed headers is refused with `ErrUnsignedHeaders` (400 `AccessDenied`,
"There were headers present in the request which were not signed"), as
AWS S3 refuses it. The check is `checkUnsignedHeaders`
(`cmd/signature-v4-utils.go`). It replaces `checkMetaHeaders`, which did
the same for `x-amz-meta-*` only, and it runs on all three V4 paths:

- presigned (`doesPresignedSignatureMatch`), where `checkMetaHeaders` ran:
  after the signed headers are read, before the time and signature checks;
- `Authorization` header (`doesSignatureMatch`), after the signature
  matched;
- streaming seed (`calculateSeedSignature`), after the signature matched.

`X-Amz-Content-Sha256` is the one exception (below).

## Why

Reported against `aursu.16` (a user's test cluster, 2026-12-17) and
published as CVE-2026-97731 (presigned PUT) and CVE-2026-122267 (presigned
UploadPart), "PickBucket", 2026-12-14/15.

- A presigned URL signs the headers in `X-Amz-SignedHeaders`, usually only
  `host`. `doesPresignedSignatureMatch` built the canonical request from
  those headers and never looked at the others.
- The router sends a PUT carrying `x-amz-copy-source` to CopyObject
  (`cmd/api-router.go`, CopyObject route) or, with `uploadId` and
  `partNumber`, to CopyObjectPart, whether or not that header was signed.
- CopyObject authorises the copy source for the request's credentials
  (`checkCopySourceAuth`), the key that signed the URL.

So the holder of an upload URL for one key could copy into it any object,
in any bucket, that the application's key can read, and read it back.
The live run (exploit below) copied a victim object and an object from
another bucket on `aursu.16`. The same holds for a request signed in the
`Authorization` header and replayed within its 15 minutes with the
header added: an application that signs a request on its server and hands
it to a browser to send is open the same way. The production version the
report names, `RELEASE.2025-02-28T09-55-16Z`, has the same check and the
same route (the route dates from 2019). The archived upstream has no fix.

**How the fork missed it.** Note 20 (2026-11-23) listed granary's fix
`2b69e2cd73c1` ("`x-amz-*` headers not in `SignedHeaders` are accepted")
as a candidate for a later change. Its source, pgsty `1233254309b1`
(2026-09-10), names the CopyObject consequence in its title. The
candidate was not assessed against the fix bar and did not reach the
backlog, so no release plan carried it.

Other `x-amz-*` headers added the same way change what a signed request
does (tagging, metadata directive, object lock, encryption, storage
class, copy-source range). The check covers them all instead of naming the
copy source.

## How

`checkUnsignedHeaders(signedHeaders, r)` walks the request's headers. For
each name with the `X-Amz-` prefix (any case) it checks that the
canonical name is a key of the map `extractSignedHeaders` built from the
signed-headers list. It checks names, not values: a signed header's values
are the ones the signature covers, since `extractSignedHeaders` took them
from the request. A second value for a signed header changes the
canonical request and fails the signature.

`X-Amz-Content-Sha256` is exempt. Its value is the payload hash that goes
into the canonical request on every path (`getContentSha256Cksum`), so a
changed value fails the signature anyway. Clients send it unsigned beside
presigned URLs, and so does every request this package's tests build
(`newTestRequest`).

On the header and streaming paths the check runs after the signature
matched, so a request with a bad signature keeps its error. On the
presigned path it stays where `checkMetaHeaders` was.

A handler may verify the same request twice (CopyObject checks the
destination, then the copy source). The presigned verifier writes the
signature age into the request, but under `X-Minio-Internal-Signature-Age`
(`signatureAgeHeader`), as the request tags for policies go under
`X-Minio-Internal-Request-Tagging`. No `x-amz-*` header is written into a
request before a V4 signature check (POST policy's `X-Amz-Tagging` is set
after its form signature, which is not V4 header signing), so the second
check gives the same answer. The tests verify it.

Presigned V2 and header V2 were never open: their string to sign holds
every `x-amz-*` header (`canonicalizedAmzHeadersV2`).

## Alternatives rejected

- **Refuse only `x-amz-copy-source` (and its range) when unsigned.** Closes
  the two CVEs, not the class: the next header that changes an operation
  would be open again.
- **Only the presigned path.** Closes the CVEs, but leaves a replayed
  header-signed request open. AWS S3 checks both. minio-go (used by mc,
  the console and the Operator) and botocore (boto3, aws-cli) sign the
  `x-amz-*` headers they send; the live controls confirm it for mc and for
  boto3 1.35.99 and 1.45.2.
- **A rule at the ingress** ("refuse `x-amz-copy-source` with
  `X-Amz-Signature`"). A mitigation for deployments that cannot upgrade at
  once, not a fix: it misses the replayed header-signed request and every
  other header.
- **pgsty `1233254309b1` and granary `2b69e2cd73c1`**, read as a
  checklist. Both refuse unsigned `x-amz-*` on all V4 paths with the
  payload-hash exception, as here. Both also exempt their own
  `x-amz-signature-age` scratch header (granary only for one value) and
  move a synthesized `X-Amz-Tagging` after verification. The fork needs
  neither: those headers are `X-Minio-Internal-*` here (the server-only
  condition keys, note 132). Their code is not taken.

## Limits

- A client that sends an `x-amz-*` header without signing it is refused
  now. AWS S3 refuses it too. A CDN that adds such a header on the way to
  MinIO (CloudFront's `X-Amz-Cf-Id`) makes every request through it
  refused; no exception is made for it.
- `X-Minio-*` headers are not covered. Those that change a request need
  their own permission (`x-minio-source-*` needs `s3:ReplicateObject`) or
  act within the object the URL names (`x-minio-extract`).
- The query string of a presigned URL is signed as a whole; nothing
  changes there.

## Tests

- `TestCheckUnsignedHeaders` (`cmd/signature-v4-utils_test.go`, replaces
  `TestCheckMetaHeaders`): signed headers, a second value of a signed
  header, the payload hash in either case, headers without the prefix,
  and eight unsigned `x-amz-*` headers, lower case and empty value
  included.
- `TestUnsignedAmzHeadersOnEverySignaturePath`
  (`cmd/signature-unsigned-headers_test.go`): real signatures on the
  presigned, `Authorization` and streaming paths. Each of eight headers
  added after signing is refused; signed, it passes. A presigned request
  verified twice gives the same answer. A bad signature keeps
  `SignatureDoesNotMatch`.
- `TestPresignedUploadURLCannotCopy`: the report through the router, in
  every object-layer setup: presigned PUT with a copy source from the same
  and from another bucket, presigned UploadPart with and without a range,
  a header-signed PUT replayed; each 400 and nothing written. Controls: the
  presigned PUT stores its body; a CopyObject with the copy source signed
  copies.
- On `master` (`e307175fe`) the last two fail on every path and in all 16
  setups: the copies are written.
- Upstream tests that set the copy headers after signing
  (`object-handlers_test.go`) now sign them, as clients do;
  `TestCopyFromReservedBuckets` passes its copy source to the signer.
- Live: `fork/test/exploits/presigned-copy-source/` (results in its
  README).
