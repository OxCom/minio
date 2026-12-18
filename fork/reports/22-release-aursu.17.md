# 22 — Release RELEASE.2026-12-17T22-36-52Z.aursu.17

Date: 2026-12-17.

| | |
|---|---|
| Tag | `RELEASE.2026-12-17T22-36-52Z.aursu.17` (annotated) on `master` `490a0377e`, the merge of #243 |
| Image | `ghcr.io/aursu/minio:RELEASE.2026-12-17T22-36-52Z.aursu.17`, also tagged `:latest` |
| Digest | `sha256:29f4b4238cab82c2b4be955730bc31848382da53dd41c79faa3bcef740214830`, the same for both tags |
| Package | public: the manifest is served to an anonymous token (HTTP 200). Image size 244 MB |
| `minio --version` | `minio version RELEASE.2026-12-17T22-36-52Z.aursu.17 (commit-id=490a0377e3f8f55a618640576160a41bd0b49474); go1.27.5 linux/amd64` |
| Workflow | "Release image" run `50174631682`, started by the tag push; every job green on the first attempt (build, check, publish; GitHub Release; Release binaries) |
| GitHub Release | created by the run from `fork/releases/aursu.17.md`; published 2026-12-17 22:43:59 UTC; the latest release |
| Binaries | `minio-linux-amd64` (122 781 856 bytes) and `minio-linux-arm64` (114 294 944 bytes), each with `.sha256sum` and `.minisig` |
| Since `aursu.16` | #241–#243 and `e83b584f6` |
| Console | `aursu/console` `3538596a5f4d` (#43), was `1d4c91ddb954` |
| `mc` | `aursu/mc` `RELEASE.2026-12-15T01-27-25Z.aursu.9` / `fb598dfc`, was aursu.8 |

## What is in it

A security release with one fix, made as a release of its own (Alexander,
2026-12-17) so that it does not wait for the planned work:

- **#242, note 175:** a V4-signed request carrying an `x-amz-*` header its
  signature does not cover is refused with 400 `AccessDenied`, on the
  presigned, header and streaming paths (`x-amz-content-sha256` exempt).
  Closes CVE-2026-97731 / CVE-2026-122267: a presigned upload URL plus an
  unsigned `x-amz-copy-source` copied any object the signer could read into
  the upload key (CopyObject, UploadPartCopy, and a replayed header-signed
  PUT). Exploit `fork/test/exploits/presigned-copy-source/`.
- `e83b584f6` (note 174), merged after the aursu.16 tag: the bundled mc
  aursu.9 and the console that names it.
- #243: the release text. #241: aursu.16's chart and report 21.

## Independent review

None, by Alexander's decision (2026-12-17). The change is small and
measured: tests that fail on `master`, the exploit before and after, full
CI.

## Checklist before the tag (`fork/releases/README.md`)

Run on `7cc59f7e3` (the merge of #242); #243 adds only the release text.

| # | Check | Result |
|---|---|---|
| 1 | `go mod verify`, `go build ./...`, govulncheck v1.10.0 (go1.27.5) | verified, built; govulncheck: no symbol or package results; one module-level: GO-2026-7150, `github.com/gobwas/ws` v1.5.0 `wsflate` (fixed in v1.6.0), not imported. New since aursu.16 |
| 2 | console production audit, `3538596a5f4d` | one moderate: GHSA-rfgr-cjwv-66j6, `semver` < 7.8.6 via `node-gyp` 12.4.0, an install-time build tool not in the UI bundle. New since aursu.16 |
| 3 | OSV `github.com/minio/minio` | 28 entries, 15 CVEs, newest 2026-06-25: unchanged; the two CVEs above not listed yet |
| 4 | GitHub Go advisories since 2026-12-15 vs `go.sum` | one advisory (`go.qbee.io/transport`), no match |
| 5 | base digests of `Dockerfile.release` | all three resolve; `9-ubi-micro` `5a63da5c…` valid until the Sunday 2026-12-20 rebuild |
| 6 | release text | #243 merged; the tagged merge commit carries no CI-skip marker |
| 7 | `mc` aursu.9 `fb598dfc`, govulncheck | no vulnerabilities |

The two new findings of checks 1 and 2 are not reachable in this release;
both bumps go into the next one.

## CI on the way

- #242: 22 of 22 green. The first run of "Advanced Tests" hung in "Test
  Decom" for over an hour: `decom-encrypted-kes.sh` failed to download KES
  from the archived `minio/kes` `releases/latest`, the server stopped on
  `FATAL Failed to connect to KMS`, and `mc ready` waited without a bound.
  The same five decom scripts passed on the branch on media-gw in 354 s;
  the rerun passed in 37 min. Fixed for the scripts by #244 (note 176): KES
  built from `aursu/minio-kes` at a pinned commit, `mc ready` bounded at
  120 s.
- The full `go test ./cmd/` of #242 on media-gw: 837 passed, 0 failed, 6
  skipped, in a container with `/.dockerenv` removed: with it, the server
  takes itself for an orchestrated deployment and `UpdateIsLocal` waits
  forever for `localhost` endpoints (`TestCreateServerEndpoints`,
  `TestCreateEndpoints`).
- #243: release text only.

## Check of the published release

- `:<tag>` and `:latest` have the same digest; anonymous manifest 200.
- The amd64 and arm64 binaries pass sha256 and minisign; the amd64 binary
  equals `/usr/bin/minio` in the image:
  `100060f5685d622b3880feda37a79f21f76625da18fc33a66bcf2d7018212aee`.
- The exploit against the published image, boto3 1.35.99 and 1.45.2: the
  four attacks answer 400 and write nothing; presigned V2 403; every boto3
  control and the bundled mc aursu.9 controls (streaming `cp`, multipart,
  `--attr`, server-side copy, tags, mirror, admin info) pass.
- Pages (`aursu/aursu.github.io`) rebuilt after the binaries were attached;
  the update information names aursu.17 with the sha256 above.
- Self-update: an aursu.16 server updated by `mc admin update` to aursu.17,
  online after the restart, the binary on disk equal to the release's.

## After the tag

- The chart (`helm/minio`, version 5.4.13) and the docker-compose example
  default to this release (this pull request).
- `aursu/operator`: this release becomes the default MinIO image in the
  Operator's own release work. The behaviour change (unsigned `x-amz-*`
  headers refused; proxies that add them) goes into its upgrade notes.
