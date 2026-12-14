# 173 — No start on the default credentials when a credential file is missing or empty

Date: 2026-12-14.

## What

The root credentials can come from files named by four variables:
`MINIO_ROOT_USER_FILE`, `MINIO_ROOT_PASSWORD_FILE`, `MINIO_ACCESS_KEY_FILE`
and `MINIO_SECRET_KEY_FILE`.

- **An empty file stops the server.** `readCredentialFile`
  (`cmd/common-main.go`) returns an error, and `loadEnvVarsFromFiles` fails
  on it as it already did on an unreadable file.
- **A missing file is listed, not an error by itself.** `readCredentialFile`
  adds `<variable>=<path>` to `credentialFilesMissing`.
- **No fallback while a file is missing.** When no root credentials are set
  and the server would fall back to `minioadmin`/`minioadmin`
  (`cmd/server-main.go`), it stops instead if `credentialFilesMissing` is
  not empty. The message names the files it did not find.

`readFromSecret` no longer turns "not there" into an empty value; its only
callers are the four credential files.

## Why

Found in the docs audit of the credential variables, confirmed in the code.

- **The old behaviour.** A missing file and an empty file were both ignored.
  With no other credentials, the server started on the default credentials,
  with only a startup warning. A mistyped path, a secret that was not
  mounted, or an empty secret thus left the deployment open to
  `minioadmin`/`minioadmin`. That does not change until someone notices.
- **Where it comes from.** This is upstream behaviour.

The release image (`Dockerfile.release`) sets
`MINIO_ROOT_USER_FILE=access_key`, `MINIO_ROOT_PASSWORD_FILE=secret_key`,
`MINIO_ACCESS_KEY_FILE=access_key` and `MINIO_SECRET_KEY_FILE=secret_key`
by default. So a set variable does not show that the operator meant to use
a file, and a missing file cannot be an error by itself. Every container
given plain `MINIO_ROOT_USER`/`MINIO_ROOT_PASSWORD` would stop starting. A
missing file matters only when the server would otherwise fall back to the
defaults.

## Alternatives rejected

These were weighed with Alexander, who chose this variant.

- **Stop on an empty file only.** Safe for the image, but it leaves the
  mistyped path and the unmounted secret open.
- **Drop the defaults from the image and stop on any missing file.** That
  breaks deployments that rely on Docker secrets named `access_key` and
  `secret_key` without setting a variable.
- **Stop whenever the credentials are the defaults.** That would also refuse
  an operator who sets `minioadmin` explicitly. Upstream allows that with a
  warning, and it is not the defect here.

## Limits

- **Image quickstart.** A container of the release image started with no
  credentials at all now stops rather than running on `minioadmin`. To run
  on the defaults, set them explicitly.
- **Outside the image.** A server started without any credential variable
  still runs on the defaults with a warning, as before.
- **Other `*_FILE` variables.** `MINIO_KMS_SECRET_KEY_FILE` and
  `MINIO_CONFIG_ENV_FILE` are unchanged.

## Test setup changed

`docs/resiliency/docker-compose.yaml` started the image with no
credentials and logged in as `minioadmin`: case C1 of the live check. It now
sets `MINIO_ROOT_USER`/`MINIO_ROOT_PASSWORD` to `minioadmin` explicitly. The
upgrade test sets its credentials in `buildscripts/upgrade-tests/minio.env`
and is unchanged.

## Tests

- **Unit test.** `cmd/common-main_test.go`, `Test_readCredentialFile`:
  - a file with a value is read;
  - an empty file is an error;
  - a missing file gives "" and is listed;
  - `defaultCredentialsRefused` names it.
- **Live check.** `fork/test/exploits/root-credential-files/e2e.sh` runs six
  cases on aursu.15, master and this branch. Results are in its README.
