# 148 — the STS trace test subscribes to HTTP events only

Date: 2026-12-12.

## What

`TestSTSTraceHasNoSecrets` (`cmd/sts-trace_test.go`, note 142) used to
subscribe to the trace with `madmin.TraceAll`. It now subscribes with
`madmin.TraceS3|madmin.TraceInternal`. Requests to `s3.*` are traced as
`TraceS3` and requests to `sts.*` as `TraceInternal` (`cmd/http-tracer.go`).

Only the test changes; the server code is untouched.

## Why

The test failed on the CI of #212, in `Test: 5, ServerType: Erasure`, with
this message:

`trace events seen: map[BOOTSTRAP:true os.Lstat:true … storage.WalkDir:true];
want sts.AssumeRole, s3.ListObjectsV2 and s3.GetObject`

Two things together lose the HTTP events:

- `globalTrace.Publish` does not wait: when a subscriber's channel is full,
  the event is dropped (`internal/pubsub/pubsub.go`, the `select` with
  `default`).
- The test reads its 1000-event channel only after all of its requests are
  done.

With `TraceAll`, the OS and storage events of a setup with several drives
fill that channel before it is read. Then the AssumeRole, ListObjectsV2 and
GetObject events that come after them are dropped. Whether the buffer
overflows depends on how much background work the runner does. That is why
the test passed on #207 and failed on #212.

Measured on media-gw, `--cpus 2`, 2026-12-12, events already waiting when
the test starts reading (channel capacity 1000, two runs each, same numbers
both times):

| Server type | `TraceAll` | `TraceS3\|TraceInternal` |
|---|---|---|
| ErasureSD | 32 | 4 |
| Erasure | 452 | 4 |
| ErasureSet | 548 | 4 |

Five full runs of the suite with each variant all passed on media-gw. The
flake does not reproduce there; the table shows how close it comes.

## Why not the obvious alternatives

- **A larger buffer.** It only moves the threshold. The storage events grow
  with the number of drives and with background work, and there would still
  be no bound.
- **Reading the channel in a goroutine while the requests run.** That works,
  but it is more code than the test needs. The events it would add are the
  OS and storage ones, and those carry no `HTTP` part: the test already
  skipped them unsearched. The narrower subscription checks exactly what was
  checked before.

`mc admin trace` also subscribes to the S3 type by default; `TraceAll` was
never what the note 142 scenario needed.
