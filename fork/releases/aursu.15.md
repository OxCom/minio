Security release: policy wildcards in bounded time, no credentials in trace, server info, batch job descriptions or zip indexes; check-config catches four more failing configurations

aursu.14 plus the following. **Every deployment should upgrade.** None of these fixes changes a request that aursu.14 answered correctly. Read "Changes you may notice" if you use `mc admin trace`, `mc admin info` or `minio server --check-config`.

**Security**

These were fixed in the closed MinIO AIStor and are open in upstream MinIO and in aursu.14. There is no public advisory for them.

- **Policy wildcards could cost exponential CPU** (#206, #212). A `*` in a policy resource or a `StringLike` condition was matched by trying every way to place the stars. A user allowed to set a bucket policy could write a resource with a dozen stars. Every anonymous GET it applied to then took seconds of CPU: 19.8 s with 10 stars and a 40-byte name, measured on aursu.14. The server went on matching after the client gave up, so a few requests kept two CPUs busy for over a minute. The policy is stored with the bucket and survives a restart. Matching now takes time proportional to the length of the name times the length of the pattern, with the same results: the same request is refused in 0.005 s. The matcher lives in `minio/pkg`, which this release replaces with [aursu/minio-pkg](https://github.com/aursu/minio-pkg) `v3.1.3-aursu.1` (`v3.1.3` plus this change). The policy engine, the console and `mc` code built into the server all use it. AIStor fixed this in RELEASE.2026-09-19.
- **`mc admin trace` showed credentials** (#207). A user with `admin:ServerTrace` could read:
  - in an STS call's body, the issued `SecretAccessKey` and `SessionToken`, and an `LDAPPassword` or identity token sent in;
  - the request signature in `Authorization` and in presigned URLs, and `X-Amz-Security-Token`;
  - the SSE-C key headers.

  STS calls are now traced without their bodies (errors are still traced in full). Signatures, session tokens, passwords and identity tokens are shown as `*REDACTED*`, and an `Authorization` header keeps its scheme, access key and signed header names. AIStor fixed this in RELEASE.2026-09-07.
- **Server info showed environment values** (#208). The server info of `mc admin info`, which the built-in `diagnostics` policy may read, listed every `MINIO*` environment variable. It redacted only a fixed list, so a `diagnostics` user saw webhook auth tokens, the NATS token and a Postgres connection string with its password in clear. The Operator passes a tenant's configuration this way. With `_MINIO_SERVER_DEBUG=on`, the start-up log printed the same values. Now every value is `*** EXISTS, REDACTED ***`, and the debug log prints names only. AIStor fixed this in RELEASE.2026-02-02 and RELEASE.2026-09-07.
- **`mc batch describe` showed a replication job's secret keys** (#209). A user with `admin:DescribeBatchJob` got the secret key and session token of the job's source and target, and the notification token, in clear. For key rotation jobs nothing was redacted. These are now `*REDACTED*`; access keys and endpoints stay. AIStor fixed this in RELEASE.2026-07-24.
- **The file list of an encrypted zip archive was stored in clear** (#210). For the zip extension (`x-minio-extract`), the server keeps an index of an archive's entries (names, sizes, offsets) next to the object on every drive. GET and HEAD stored it encrypted. Three paths stored it in clear:
  - listing inside an SSE-S3 or SSE-KMS archive;
  - uploading an archive with `x-minio-extract`;
  - completing a multipart upload with `x-minio-extract`.

  The content stayed encrypted; its table of contents did not. The index is now encrypted on every path. With SSE-C, where the server has no key, it is not stored. An index stored in clear by an earlier release is replaced the next time the archive is read. AIStor fixed this in RELEASE.2026-05-28.

**Fixes**

- **`minio server --check-config` answered "valid" for configurations a real start refuses** (#211). The Operator relies on this check before it restarts every server of a tenant at once, so each such case meant a tenant that did not come back. The check now also catches:
  - a parity that does not fit every pool: pools with different set sizes and no storage class, or a parity above half of a 1- or 2-drive set;
  - in a multi-server layout, port 0 in `--address` or `MINIO_ADDRESS`, and `https://` endpoints without certificates or `http://` endpoints with them;
  - KES and MinIO KMS settings the server cannot load: keys, certificates, the CA path;
  - `--ftp` and `--sftp` options a start would refuse: malformed values, bad ports or algorithms, missing or unreadable keys and certificates.

**Changes you may notice**

- `mc admin trace` shows `*REDACTED*` where it showed signatures, session tokens and passwords, and STS calls without their request and response bodies (#207).
- `mc admin info --json` and health reports show `*** EXISTS, REDACTED ***` for every `MINIO*` environment value (#208).
- `mc batch describe` shows `*REDACTED*` for secret keys and tokens (#209).
- `--check-config` exits 2 for the configurations listed under "Fixes", which aursu.14 called valid (#211).
- With `--ftp` and TLS, a certificate pair that cannot be loaded is reported as "invalid TLS arguments provided" before the FTP server starts. It was fatal before as well, with another message after "listening on" (#211).
- The bundled `mc` (aursu/mc `RELEASE.2026-12-11T18-12-32Z.aursu.8`) and the console are those of aursu.14.

**Upgrade notes**

- **`--check-config` now reads the files a start reads:** the SFTP host key, the FTP certificate and key, and the KES client certificate, key and CA. Run the check where those files are mounted, as the server is. Run elsewhere, a valid configuration is reported invalid.
