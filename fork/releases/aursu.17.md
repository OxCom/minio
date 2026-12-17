Security release: a presigned upload URL can no longer copy other objects (CVE-2026-97731, CVE-2026-122267)

aursu.16 plus the following. **Every deployment should upgrade**, above all one that hands out presigned upload URLs. Read "Changes you may notice" if a proxy in front of MinIO adds `x-amz-*` headers to requests.

**Security**

- **A presigned upload URL could copy any object its signer can read** (CVE-2026-97731, CVE-2026-122267; #242). A request signed with Signature V4 is valid only for the headers its signature lists. The server checked that rule for `x-amz-meta-*` headers on presigned URLs only, and for no other `x-amz-*` header on any signature path. A `PUT` that carries `x-amz-copy-source` is a CopyObject, and with `uploadId` and `partNumber` an UploadPartCopy, and the copy source is authorized with the signer's credentials. So whoever held a presigned URL for an upload could add an unsigned `x-amz-copy-source` header and have the server copy another object, from the same bucket or from any bucket the signer can read, into the upload key, and then read it back. A request signed in its `Authorization` header and captured once could be replayed the same way until it expired. Measured on aursu.16 with boto3 1.35.99 and 1.45.2: a presigned `PUT`, a presigned UploadPart and a replayed header-signed `PUT` each answered 200 and stored the other object's bytes. Presigned Signature V2 URLs were not affected: Signature V2 signs every `x-amz-*` header.

  Now any `x-amz-*` header that the signature does not cover is refused with 400 `AccessDenied` ("There were headers present in the request which were not signed"), for presigned URLs, for header signatures and for streaming (chunked) uploads. `x-amz-content-sha256` is exempt: its value is already part of the signature as the payload hash. Upstream MinIO is archived and has no fix; the Chainguard fork fixed it in RELEASE.2026-09-22.

**Also in this release**

- The bundled `mc` is aursu/mc `RELEASE.2026-12-15T01-27-25Z.aursu.9`, and the console the commit that names it. With aursu.8, `mc admin user svcacct add --policy` and `svcacct info --policy` refused a policy naming `s3:ForceDeleteObject`, the permission aursu.16 added for force-delete.

**Changes you may notice**

- A request whose signature does not list one of its `x-amz-*` headers is refused with 400 `AccessDenied` (#242). Clients that sign every `x-amz-*` header they send are not affected; minio-go (used by `mc`, the console and the Operator) and botocore (boto3, aws-cli) do, checked with `mc` and with boto3 1.35.99 and 1.45.2. A proxy or CDN that adds an `x-amz-*` header after the client signed the request (CloudFront adds `X-Amz-Cf-Id`) makes every such request fail: remove the header at the proxy before it reaches MinIO.

**Upgrade notes**

- **Objects copied through this hole by earlier releases stay where they were copied.** If presigned upload URLs were handed to people who should not read other objects, look in the access or audit logs for `PUT` requests that carry `x-amz-copy-source` and were authorized by a presigned URL (`X-Amz-Signature` in the query) or by a signature whose `SignedHeaders` does not name `x-amz-copy-source`.
