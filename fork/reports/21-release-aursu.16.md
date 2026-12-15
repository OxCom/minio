# 21 — Release RELEASE.2026-12-14T23-54-00Z.aursu.16

Date: 2026-12-15.

| | |
|---|---|
| Tag | `RELEASE.2026-12-14T23-54-00Z.aursu.16` (annotated) on `master` `5e33503f5`, the merge of #240 |
| Image | `ghcr.io/aursu/minio:RELEASE.2026-12-14T23-54-00Z.aursu.16`, also tagged `:latest` |
| Digest | `sha256:82d95b33f8261f73e9e774e25b3d95c80612a3f00a1c8063832436d7cfbdfe7d`, the same for both tags |
| Package | public: the manifest is served to an anonymous token (HTTP 200). Image size 244 MB |
| `minio --version` | `minio version RELEASE.2026-12-14T23-54-00Z.aursu.16 (commit-id=5e33503f58697602a17319fd2550b48bdecbe4dc); go1.27.5 linux/amd64` |
| Workflow | "Release image" run `49423906664`, started by the tag push. Five jobs, all green on the first attempt: build, check, publish; GitHub Release; Release binaries build, check on arm64, attach |
| GitHub Release | created by the run, with title and text from `fork/releases/aursu.16.md`; published 2026-12-15 00:01:50 UTC; the latest release |
| Binaries | `minio-linux-amd64` (122 781 856 bytes) and `minio-linux-arm64` (114 294 944 bytes), each with `.sha256sum` and `.minisig` |
| Since `aursu.15` | #215–#240 |
| Console | `aursu/console` `1d4c91ddb954`, unchanged since aursu.14 |
| `mc` | `aursu/mc` `RELEASE.2026-12-11T18-12-32Z.aursu.8` / `0cb64b14`, unchanged |
| `minio/pkg` | replaced by `aursu/minio-pkg` `v3.1.3-aursu.2` (`759fa34`): aursu.1 plus the action `s3:ForceDeleteObject` |

## What is in it

A security and data release. The release text (`fork/releases/aursu.16.md`)
has the details, the changes a user may notice and the upgrade notes. By
pull request:

- Security:
  - audit records redact the internode token, presigned signatures, STS
    tokens and SSE-C keys (#216, note 149; #229, note 160);
  - force-delete of an object needs `s3:ForceDeleteObject`, is checked on
    the keys under the name, and refuses a `versionId` (#217, note 150;
    #232, note 163; #236, note 166; #239, note 169; #240, note 172);
  - the prefix usage of account info is cached per bucket (#218, note 151);
  - a missing or empty root credential file no longer starts the server on
    `minioadmin` (#240, note 173).
- Data lost or wrong:
  - an overwrite stays in the pool that holds the key (#219, note 152);
  - key rotation changes only the encryption key (#220, note 153), and a
    job from the generated template keeps its filter (#238, note 168);
  - batch replication from a remote source and replication `And` filters
    select the right objects (#221, note 154; #222, note 155);
  - lifecycle "expire all versions" rechecks the newest version and locks
    the key in every pool and set (#223, note 156; #232, note 163; #235,
    note 167); batch expiry takes the same lock (#239, note 170);
  - deleting a key keeps the keys nested under its name (#231, note 162;
    #234, note 165; #239, note 171);
  - decommission and rebalance keep a newer copy, move nested keys and use
    the current lifecycle configuration (#224, note 157; #230, note 161;
    #231, note 162; #233, note 164);
  - `partNumber` reads the part with that number (#225, note 158; #229).
- Fixes of the fixes, from the external reviews: #228 (note 159), #229
  (note 160), #232–#236, #239, #240.
- Build, release text and chart: #215 (chart 5.4.11, report 20), #226 (the
  `9-ubi-micro` re-pin), #227 and #237 (release text).

Each fix of a lead from the AIStor release notes was measured on aursu.15
with a live exploit before and after (`fork/test/exploits/`).

## Independent review

Four external reviews (Gemini), each verified against the code and its PoCs
re-run on the build server before anything was fixed:

- Review 12 (#216–#225): two regressions (force-delete of `prefix/` refused
  even for root, from #217; a zero modification time breaking `partNumber`,
  from #225) and fixes left incomplete (expiry not locked on other pools,
  pools with read quorum skipped, the move of an old null version over a new
  one, an unredacted STS field); fixed in #228–#232.
- Review 13 (#228–#232): two data-loss cases and an authorisation bypass, all
  in the fixes of review 12; fixed in #233–#237.
- Review 14 (#233–#237): force-delete of `dir/` erasing the object `dir`,
  batch expiry not locked per pool, and a read error wiping nested keys;
  fixed in #239 and #240.
- Review 15 (#238–#240), the final one, with a tag rule fixed in advance
  (block only a regression or a High security issue in the changed lines,
  confirmed by a run, or a false release-text claim): **tag**. Its
  below-the-bar items, and one found in its verification (the message of an
  empty credential file), are in the project's backlog.

## Checklist before the tag (`fork/releases/README.md`)

Run three times, the last on `master` `5e33503f5`, the commit under the tag,
on 2026-12-14 at about 23:30–23:51 UTC. Since aursu.15, `go.mod` changed
only in the `minio/pkg` `replace`, `Dockerfile.release` only in the
`9-ubi-micro` pin (#226), and `install-mc.sh` did not change.

| Check | Result |
|---|---|
| 1. `govulncheck` v1.10.0 `./...`, Go 1.27.5 | **No vulnerabilities found**. `go mod verify`: all modules verified. Build OK |
| 2. UI audit with `yarn npm audit --recursive --environment production --no-deprecations` on `aursu/console` `1d4c91ddb954` `web-app/` (Node 26.13.1, corepack 0.36.0) | **No audit suggestions** |
| 3. OSV for `github.com/minio/minio` | 28 entries and 15 CVEs, the same as before; the newest is from 2026-06-25 |
| 4. Libraries moved since aursu.15 | only `aursu/minio-pkg` `v3.1.3-aursu.1` → `aursu.2` (our fork). GitHub Go advisories published since 2026-12-12: none |
| 5. Base images | the three pinned digests resolve (23:51 UTC); `9-ubi-micro` `5a63da5c…` since #226, after the Sunday rebuild of 2026-12-13 |
| 6. Release text | `fork/releases/aursu.16.md` is in `master`; the merge commit has no skip-ci marker |
| 7. `mc` | aursu/mc aursu.8 (`0cb64b14`); `govulncheck` finds no vulnerabilities |

## CI on the way

- The final check state of every pull request of #216–#240 is green: 22 of
  22 each, #226 23 green and 2 skipped (release-only jobs).
- On #240 the first run had one failure, `test-resiliency`: its
  docker-compose ran the release image without credentials and logged in as
  `minioadmin`, exactly the case #240 stops. The compose file now sets
  `minioadmin` explicitly, and the next run was 22 of 22 green.

## Check of the published release

On the build server, with everything downloaded from GitHub and ghcr:

- `:<tag>` and `:latest` resolve to the same digest, and the manifest is
  served to an anonymous token.
- `minio --version` prints one line with the tag and `5e33503f5`.
- **Binaries:**
  - `sha256sum -c` is OK for both.
  - `minisign -V` with the public key
    `RWTvgOld+/06Lrk1N2l2Xl/dlFuXqfNFB94zvnrREww9vLNQix3OIt16` verifies both,
    with trusted comment
    `minio-linux-<arch> RELEASE.2026-12-14T23-54-00Z.aursu.16`.
  - `minio-linux-amd64` is byte-identical to `/usr/bin/minio` in the image
    (sha256
    `b1dfc79fb6514b4ccad56500f6ab9d1be034a46d26eb4c2ff750921e3bf1488e`).
- **Update information:** after the Pages run `49440076491`, started by
  hand, `aursu.github.io/server/minio/release/linux-amd64/minio.sha256sum`
  names this release with that sha256.
- **Self-update from aursu.15:** the aursu.15 binary from its GitHub
  Release, four drives (each a mount of its own), uid 1000, aursu/mc aursu.9.
  `mc admin update` reports "upgraded server from 2026-12-12T17:34:29Z to
  2026-12-14T23-54-00Z". The server is online again, and the binary on disk
  is the aursu.16 one.
- **This release's exploits on the published image**
  (`fork/test/exploits/*/e2e.sh`), each with the result its README gives for
  the fix:

  | Exploit | Result |
  |---|---|
  | `audit-credentials` (#216) | `Bearer` in clear 0, presigned signatures in clear 0, no token to replay; control 401 |
  | `force-delete-scope` (#217, #232, #236, #239, #240) | A1, A3–A7 refused and kept; A2 403; A2b 400; A7b 204 and `pre/a` gone |
  | `prefix-usage-cache` (#218) | bob gets his own prefix usage only; no aaa-private prefix names |
  | `pool-placement` (#219) | unversioned and versioned: one pool; 1 delete marker; GET after removing it returns the object |
  | `key-rotate-metadata` (#220) | tags and `Expires` kept, Last-Modified unchanged, the delete marker stays newest |
  | `batch-remote-filter` (#221) | tag and metadata filters copy `public/a.txt` only |
  | `replication-and-filter` (#222) | `dst` holds `public.txt` only |
  | `decom-lifecycle-snapshot` (#224) | `z/` 2000 of 2000 after the decommission |
  | `decom-overwrite-revert` (#230) | 100 docs hold the new copy, 0 the old; Complete |
  | `decom-nested-keys` (#231) | 200 nested keys readable after the drain; Complete |
  | `part-number-lookup` (#225) | each part number returns its own part; part 1 of parts 2, 3 answers 416 |
  | `sts-access-token-audit` (#229) | `WebIdentityToken` and `WebIdentityAccessToken` in clear 0 |
  | `root-credential-files` (#240) | no credentials, mistyped files: refused, naming the missing files; empty files: refused; environment pair, file pair, explicit `minioadmin`: run on that pair |

## After the tag

- The chart (`helm/minio`, version 5.4.12) and the docker-compose example
  now default to this release (this pull request). Because the release image
  no longer starts without root credentials (#240), the compose example sets
  `MINIO_ROOT_USER`/`MINIO_ROOT_PASSWORD` (they were commented out), and the
  container quickstart of `README.md` and the podman example of
  `docs/erasure/README.md` set them too. The chart always sets them (it
  generates them when they are not given).
- aursu/mc aursu.9 (`fb598dfc`, mc note 22): mc's own policy parser rejected
  `s3:ForceDeleteObject`, so `mc admin user svcacct add --policy` and
  `svcacct info --policy` failed on exactly the policies this release asks
  for. aursu.9 replaces `minio/pkg` as the server does; the server image
  ships it from its next release.
- `aursu/operator`: this release becomes the default MinIO image in the
  Operator's own release work.
