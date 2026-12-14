# 168 — Key rotation job takes the template's durations and key name

## What

`BatchKeyRotateFilter` (`cmd/batch-rotate.go`):

- `newerThan` and `olderThan` are `xtime.Duration`, as in the replicate and
  expire jobs, so they take days and weeks (`7d`, `1d12h`) as well as Go
  durations (`168h`).
- The YAML filter takes the key ID as `kmskey` as well as `kmskeyid`. If both
  name different keys, the job is refused.

`cmd/batch-rotate_gen.go` is regenerated with the pinned `aursu/msgp`.

## Why

`mc batch generate <alias> keyrotate` prints `BatchJobKeyRotateTemplate` from
madmin-go. That template writes `newerThan: "7d"`, `olderThan: "7d"` and
`kmskey: "key-id"`. The server read neither form:

- The durations were `time.Duration`. yaml.v3 parses them with
  `time.ParseDuration`, which has no `d` unit, so the job was refused.
- The key field's YAML name was `kmskeyid`. The job YAML is not decoded
  strictly (`StartBatchJob`, `yaml.Unmarshal`), so `kmskey` was dropped
  without an error. The filter then had no key, and the job re-encrypted every
  object the other filters matched under the new key, not only the objects of
  the named key. A re-encryption is not undone by itself.

The template's own comments (`e.g. 7d10h31s`) and the server's doc comment
describe the template's form, so the server is the side that was wrong. The
mismatch is upstream code, not a fork change. It was found while auditing the
batch-job docs.

## Alternatives rejected

- **Fix the template in madmin-go.** It needs a madmin-go tag and a bump in
  both minio and mc, and every mc binary already shipped keeps printing the old
  template. With the server fixed, the template is right as it is.
- **Rename the YAML field to `kmskey`.** Jobs written with `kmskeyid`, the
  only name that worked so far, would then lose their key in the same silent
  way. Both names are accepted.
- **Decode job YAML strictly.** That refuses unknown fields in every job type
  and would break jobs that carry fields the server ignores today. It is a
  wider change than this defect needs.

## Compatibility

- Go durations still parse: `xtime.ParseDuration` tries `time.ParseDuration`
  first.
- Stored jobs still decode: msgp wrote `time.Duration` as an int64, and
  `xtime.Duration` reads and writes an int64.
- `mc batch describe` prints the key as `kmskeyid`, as before. The durations
  print in Go form (`168h0m0s`), which the server reads back.

## Limits

- The template's `createdAfter: "date"` and `createdBefore: "date"` are
  placeholders the user must replace with a time. That is unchanged.
- Other unknown fields in a job are still dropped without an error.

## Tests

`cmd/batch-rotate_test.go`:

- `TestKeyRotateFilterYAML`: template durations and `kmskey`; `kmskey` alone;
  Go durations with `kmskeyid`; both names for one key; both names for
  different keys (refused); a bad duration (refused). On master the template
  case fails to parse, `kmskey` alone yields an empty key, and different keys
  are accepted.
- `TestKeyRotateFilterStoredDurations`: a filter encoded the old way
  (`msgp.AppendDuration`) decodes into the new type. It passes on master and
  on the branch.

Run: `go test -race -run 'KeyRotate|Batch' ./cmd` ok, lint 0 issues.
