# 176 — KES for the test scripts built from aursu/minio-kes; bounded `mc ready`

Date: 2026-12-17.

## What

- New `buildscripts/install-kes.sh <destination>`: builds KES from the fork
  `aursu/minio-kes` at a pinned tag and commit, **`2025-03-12T09-35-18Z`**
  (`3516828509b215fe55dde6676f219f79f101aea8`), the way the upstream release
  is built (`.goreleaser.yml`: `./cmd/kes`, `CGO_ENABLED=0`, `-trimpath`,
  `-ldflags "-s -w"`). `KES_RELEASE_TAG` and `KES_COMMIT` override the pin
  together. A failed fetch or build exits non-zero and leaves no file at the
  destination.
- `docs/distributed/decom-encrypted-kes.sh` and
  `docs/iam/policies/pbac-tests.sh` call it instead of
  `wget https://github.com/minio/kes/releases/latest/download/kes-linux-amd64`,
  and stop when it fails.
- Both scripts wait for the cluster with `wait_ready`: `mc ready` under
  `timeout 120`; on a timeout it prints the KES log and the server logs of
  that phase and exits 1.

## Why

On 2026-12-17 the "Advanced Tests" job of #242 hung in "Test Decom" for
over an hour (run 50147608401, attempt 1). The first four decom scripts had
passed by 20:22 UTC. In `decom-encrypted-kes.sh` the `wget` of KES failed,
so `chmod +x` did not run and `./kes` stayed a non-executable file
(`./kes: Permission denied`). The server then stopped with `FATAL Failed to
connect to KMS`, and `./mc ready myminio`, which has no limit of its own,
polled `:9000` until the job was cancelled at 21:29. The same five scripts
on the same branch passed on media-gw in 354 s with KES downloaded
normally. The change under test (#242) was not involved.

Two weaknesses made a transient download error a hung job:

- KES came from `minio/kes` `releases/latest`, an archived upstream repository
  and a moving target, while every other MinIO tool the scripts use comes
  from our forks at a pinned commit (mc: note 69). Alexander, 2026-12-17:
  KES comes from our fork too.
- `mc ready` without a bound. `buildscripts/disable-root.sh` and
  `buildscripts/verify-build.sh` already bound it for the same reason.

## Alternatives rejected

- **Download a release binary of `aursu/minio-kes`.** The fork has tags but
  no GitHub Releases, so there is nothing to download; publishing binaries
  would add a release pipeline for a test tool.
- **`go install github.com/minio/kes/cmd/kes@<version>`.** It resolves
  through the module proxy from `minio/kes`, not from our fork.
- **Pin the fork's `master`** (5 commits after the tag: a deprecation notice,
  CI and small code changes). The tag is the build CI used until now
  (`releases/latest` = `2025-03-12T09-35-18Z`), so the tests see the same
  KES.
- **Only check the `wget` result.** It turns the hang into a failure but
  keeps the archived, moving source.

## Tests

media-gw, `golang:1.27.5`, the branch at `a6f872988`, in its own container
(the decom scripts `pkill minio` and need `/.dockerenv` removed):

| Check | Result |
|---|---|
| `install-kes.sh /tmp/kes` | exit 0 in 20 s; `kes --version` runs (version `<unknown>` there because the container sets `GOFLAGS=-buildvcs=false`) |
| `KES_COMMIT` that does not exist | exit 1, "cannot fetch", no file left |
| `KES_RELEASE_TAG` without `KES_COMMIT` | exit 1, "set KES_RELEASE_TAG and KES_COMMIT together" |
| `decom-encrypted-kes.sh` | exit 0 in 102 s, no `BUG` line |
| `pbac-tests.sh` | exit 0 in 16 s; its two expected "Insufficient permissions" denials present |
| `decom-encrypted-kes.sh` with a `./kes` that exits at once (the job's failure mode) | `FATAL Failed to connect to KMS`, then "cluster 'myminio' not ready within 120s, logs follow" with the KES log; exit 1 after 125 s instead of polling until the job's timeout |
