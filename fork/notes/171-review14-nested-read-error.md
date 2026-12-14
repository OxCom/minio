# 171 — An exact-object delete fails when it cannot read the object's directory

Date: 2026-12-14.

## What

`deleteObjectKeepNested` (`cmd/xl-storage.go`) now treats a `readDir` error
in one of two ways:

- If the directory is not there (`errFileNotFound`, which `readDir` returns
  for ENOENT and ENOTDIR), it reports "nothing nested", and the caller
  deletes as before.
- Any other error is returned, and nothing is deleted.

## Why

Review 14 (F3, home KB `workspace/minio-fork/review-14-verification.md`).
Before, every `readDir` error meant "nothing nested". The caller then moved
the whole directory to the trash, the nested keys with it. A rename needs
neither a file descriptor nor read permission on the directory, so it
succeeds when the read failed.

The real trigger is EMFILE, when the process runs out of file descriptors
under load. EACCES needs an operator to change modes on a drive. Confirmed by
run on master `3c8a43841` with EACCES: `k/child` was deleted with `k`.

The patch proposed in review 13 had this check. Note 165 left it out.

## Alternatives rejected

- **The review's patch** (`osIsNotExist(err) || isSysErrNotDir(err)`).
  `readDir` already converts errors with `osErrToFileErr`, so those checks
  never match. A missing directory would then return an error instead of
  going the old way.

## Limits

- Review 14 F4 is in note 165: a nested key created between the read and
  the rename goes to the trash with the object.

## Tests

`cmd/nested-keys_test.go`:

- `TestDeleteObjectKeepsNestedKeysOnReadError`: the directory `k` set to
  mode 0300 on every drive. The delete of `k` fails and `k/child` stays. On
  master the delete succeeds and `k/child` is gone. The test is skipped as
  root, for whom the mode does not block reading.
- `TestDeleteObjectKeepsNestedKeysDataDirAndDirObject` (coverage, review 14
  F5): an object large enough to have a data directory, and a directory
  object `d/`, each with a nested key. Each delete leaves only the nested
  key.
