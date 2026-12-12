# 20 — Release RELEASE.2026-12-12T17-34-29Z.aursu.15

Date: 2026-12-12.

| | |
|---|---|
| Tag | `RELEASE.2026-12-12T17-34-29Z.aursu.15` (annotated) on `master` `00aace9f1`, the merge of #214 |
| Image | `ghcr.io/aursu/minio:RELEASE.2026-12-12T17-34-29Z.aursu.15`, also tagged `:latest` |
| Digest | `sha256:9cf16d9d5022427ee51e661e347502a9c21cd40bbab0b9efb38edea974637da3`, the same for both tags |
| Package | public: the manifest is served to an anonymous token (HTTP 200). Image size 244 MB |
| `minio --version` | `minio version RELEASE.2026-12-12T17-34-29Z.aursu.15 (commit-id=00aace9f1977e9292fe9fbe597c940a0dc2d0909); go1.27.5 linux/amd64` |
| Workflow | "Release image" run `49004585759`, started by the tag push. Five jobs, all green on the first attempt: build, check, publish; GitHub Release; Release binaries build, check on arm64, attach |
| GitHub Release | created by the run, with title and text from `fork/releases/aursu.15.md`; marked latest |
| Binaries | `minio-linux-amd64` (122 724 512 bytes) and `minio-linux-arm64` (114 294 944 bytes), each with `.sha256sum` and `.minisig` |
| Since `aursu.14` | #203–#214 |
| Console | `aursu/console` `1d4c91ddb954`, unchanged since aursu.14 |
| `mc` | `aursu/mc` `RELEASE.2026-12-11T18-12-32Z.aursu.8` / `0cb64b14`, unchanged |
| `minio/pkg` | replaced by `aursu/minio-pkg` `v3.1.3-aursu.1` (`677664c`): upstream v3.1.3 plus the bounded wildcard matcher |

## What is in it

A security release. The release text (`fork/releases/aursu.15.md`) has the
details and the upgrade note. In short:

- Policy wildcards are matched in O(N·M) time (#206 and #212; notes 141 and
  147; aursu/minio-pkg note 01).
- Trace without credentials: STS calls are traced without their bodies, and
  signatures, tokens and passwords are redacted (#207, note 142).
- Server info and the debug start-up print name environment variables but
  show no values (#208, note 143).
- `batch describe` redacts the source and target secret keys and session
  tokens, and the notification token (#209, note 144).
- The s3zip index of an encrypted archive is encrypted on every path (#210,
  note 145).
- `--check-config` catches four more kinds of configuration that a start
  refuses: storage class per pool, distributed port 0 and TLS against the
  endpoint scheme, KES and MinIO KMS, `--ftp` and `--sftp` (#211, note 146;
  note 131 corrected).
- Test and docs only:
  - the fan-out test client signs its list (#204, note 140);
  - the STS trace test subscribes to HTTP events only (#213, note 148);
  - note 17 corrected (#205);
  - chart 5.4.10 and report 19 (#203).

The leads #206–#210 came from the AIStor release notes. Each was rechecked on
aursu.14 and measured with a live exploit before and after its fix
(`fork/test/exploits/`).

## Independent review

Fable review 11 covered aursu/minio-pkg PR #1 (the matcher) and #211, and
found nothing critical:

- The matcher agreed with the old recursive one on 3.87 million random cases
  and on an exhaustive set.
- No mutation of its record bookkeeping changed a result.
- For #211 the reviewer checked that the start of FTP and SFTP behaves as
  before, that KMS has no false invalid, and that the checks agree with the
  real start.

Its below-the-bar items are in the project's backlog, not in this release.

## Checklist before the tag (`fork/releases/README.md`)

Run on `master` `96a1aac91`. Between that commit and `00aace9f1`, the commit
under the tag, the only change is `fork/releases/aursu.15.md`. Since
aursu.14, `go.mod` changed only in the `minio/pkg` `replace`, and
`Dockerfile.release` and `install-mc.sh` did not change.

| Check | Result |
|---|---|
| 1. `govulncheck` v1.10.0 `./...`, Go 1.27.5 | **No vulnerabilities found**. `go mod verify`: all modules verified. Build OK |
| 2. UI audit with `yarn npm audit --recursive --environment production --no-deprecations` on `aursu/console` `1d4c91ddb954` `web-app/` (Node 26.13.1, corepack 0.36.0) | **No audit suggestions** |
| 3. OSV for `github.com/minio/minio` | 28 entries and 15 CVEs, the same as before; the newest is from 2026-06-25 |
| 4. Libraries moved since aursu.14 | only `minio/pkg` → `aursu/minio-pkg` `v3.1.3-aursu.1` (our fork). Of the GitHub Go advisories published since 2026-12-11, one names a module in `go.sum`: GHSA-hwp8-w8pv-xq8f, `go-openapi/swag/yamlutils` `<= 0.27.0`. We use v0.29.2, which is not affected |
| 5. Base images | the three pinned digests resolve (2026-12-12 17:31 UTC, before the Sunday rebuild of `9-ubi-micro`) |
| 6. Release text | `fork/releases/aursu.15.md` is in `master` (#214); the merge commit has no skip-ci marker |
| 7. `mc` | aursu/mc aursu.8 (`0cb64b14`); `govulncheck` finds no vulnerabilities |

## CI on the way

- #203–#213: 22 checks on each pull request, all green.
- On #207, "Advanced Tests" failed once (`test-decom`, connection refused
  right after `mc ready`) and passed on a rerun.
- On #212, "Go on ubuntu-24.04" failed in `TestSTSTraceHasNoSecrets` (Erasure).
  The cause was in that test from #207: the trace channel overflowed with OS
  and storage events, which dropped the HTTP events. The job passed on a
  rerun, and #213 fixed the test.
- #214 (the release text only) was merged with 21 checks green and "Advanced
  Tests" still running.

## Check of the published release

On the build server, with everything downloaded from GitHub and ghcr:

- `:<tag>` and `:latest` resolve to the same digest, and the manifest is
  served to an anonymous token.
- `minio --version` prints one line with the tag and `00aace9f1`. The
  bundled `mc --version` names aursu/mc aursu.8 and `0cb64b14`.
- **Binaries:**
  - `sha256sum -c` is OK for both.
  - `minisign -V` with the public key
    `RWTvgOld+/06Lrk1N2l2Xl/dlFuXqfNFB94zvnrREww9vLNQix3OIt16` verifies both,
    with trusted comment
    `minio-linux-<arch> RELEASE.2026-12-12T17-34-29Z.aursu.15`.
  - `minio-linux-amd64` is byte-identical to `/usr/bin/minio` in the image
    (sha256
    `e88b019275a9e240ca15c039baeb8416cf7cf71bc489cd1f58152f1464c7c5b5`).
- **Update information:** after the Pages run `49007000265`, started by
  hand, `aursu.github.io/server/minio/release/linux-amd64/minio.sha256sum`
  names this release with that sha256 (`x-cache: MISS`).
- **Self-update from aursu.14:** the aursu.14 binary from its GitHub
  Release, four drives (each a mount of its own), uid 1000, aursu/mc aursu.8.
  `mc admin update` reports "upgraded server from 2026-12-11T23:52:10Z to
  2026-12-12T17-34-29Z". The server is online again, and the binary on disk
  is the aursu.15 one.
- **This release's exploits on the published image**
  (`fork/test/exploits/*/e2e.sh`):

  | Exploit | Result |
  |---|---|
  | `policy-wildcard-cpu` (#206) | 403 within 0.001–0.005 s for a 60-byte key; server CPU 0.00 % 20 s later; a root `mc ls` took about 1 s |
  | `trace-credentials` (#207) | the issued secret key, session token, presigned signature and the user's secret key each appear in 0 trace lines; 0 `Authorization` lines carry a clear signature |
  | `serverinfo-env` (#208) | `mc admin info` as `diag` serves 0 secret values; the debug start-up print writes 0 |
  | `batch-describe` (#209) | the remote source secret key appears 0 times in the description, the notification token 0 times |
  | `zip-index-encryption` (#210) | 0 entry names in clear on the drives after an extract upload, a listing and a GET; SSE-C answers `InvalidArgument` |

  The first run of `serverinfo-env` stopped before its check. It waits 60 s
  for the server's `API:` line, and that time ran out although the server
  had started. Run again on its own, it passed in 13 s.

## After the tag

- The chart (`helm/minio`, version 5.4.11) and the docker-compose example
  now default to this release (this pull request).
- `aursu/operator`: this release becomes the default MinIO image of
  `v7.1.1-aursu.10`, in the Operator's own release work. The Operator's
  `--check-config` pod copies the server pod template, so it mounts the
  files that #211's checks read.
