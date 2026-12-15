# 174 — mc pinned to aursu/mc aursu.9, console to the commit naming it

Date: 2026-12-15.

## What

- `buildscripts/install-mc.sh`: the default pin moves from aursu.8
  (`0cb64b14`, note 139) to **`RELEASE.2026-12-15T01-27-25Z.aursu.9`**
  (`fb598dfc14077cb8c117cae15da62fd75f59121d`).
- `go.mod`:
  - `replace github.com/minio/mc => github.com/aursu/mc
    v0.0.0-20261215012335-fb598dfc1407`;
  - `replace github.com/minio/console => github.com/aursu/console
    v1.7.7-0.20261215020937-3538596a5f4d`, the merge of aursu/console #43
    (its note 30), whose own `replace` of mc moves to aursu.9. Before:
    `1d4c91ddb954`.

  `go mod tidy` moves nothing else; `go.sum` changes only in the mc and
  console lines.
- `fork/memory/minio-images-removed.md` names the new `ghcr.io/aursu/mc`
  image.

## Why

`/usr/bin/mc` in the server image is aursu/mc aursu.8 in aursu.16. Its own
policy parser, from upstream `minio/pkg` v3.1.0, rejects
`s3:ForceDeleteObject`, the action aursu.16 adds (note 150): `mc admin
user svcacct add --policy` and `mc admin user svcacct info --policy`
failed with "unsupported action" on exactly the policies the release text
asks administrators to write. Measured with the bundled mc against the
published aursu.16 image (aursu/mc note 22). aursu.9 replaces `minio/pkg`
with `aursu/minio-pkg v3.1.3-aursu.2`, as the server does. Pinning the
console commit that names the same mc keeps the server, the console and
`/usr/bin/mc` on one mc release, as notes 89, 101, 124, 130 and 139 did.

**The server binary does not change in substance:**

- Between the two console pins no Go source changes: `go.mod`, `go.sum`,
  the `test-integration` target of its Makefile and a note.
- Between aursu.8 and aursu.9 the only Go file of mc that changes is a
  test (`cmd/policy-server-actions_test.go`). mc's `replace` of
  `minio/pkg` does not act inside the server's build; the server's own
  `replace` already gave mc's code `aursu/minio-pkg v3.1.3-aursu.2`.

What changes in the server binary is the mc and console module versions
recorded in its build information. What changes in the image is
`/usr/bin/mc`.

## Checks

On the build host with `golang:1.27.5`, `GOTOOLCHAIN=local`:

- `go mod tidy`, `go mod verify`, `go build ./...`, `go vet ./cmd/`: ok;
  govulncheck v1.10.0: no vulnerabilities found.
- `buildscripts/install-mc.sh` builds the pinned release and logs
  `install-mc: mc version RELEASE.2026-12-15T01-27-25Z.aursu.9
  (commit-id=fb598dfc14077cb8c117cae15da62fd75f59121d); go1.27.5
  linux/amd64`.
- The image is built and smoke-tested by "Release image" on this pull
  request (it watches `install-mc.sh`).
