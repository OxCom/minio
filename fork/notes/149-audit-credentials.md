# 149 — audit entries no longer carry credentials

Date: 2026-12-13.

## What

1. **Audit entries redact secrets** (`audit.ToEntry`,
   `internal/logger/message/audit/entry.go`), for every request that is
   audited: S3, admin, STS and the grid routes.
   - Request headers go through `xhttp.RedactHeaders`: `Authorization`
     keeps the scheme, the access key and the signed headers and loses the
     signature; any other scheme, such as the internode `Bearer` token, keeps
     only its name. `X-Amz-Security-Token` and both SSE-C key headers become
     `*REDACTED*`.
   - Query values of `X-Amz-Signature`, `X-Amz-Security-Token`, `Signature`,
     `LDAPPassword`, `WebIdentityToken` and `Token` become `*REDACTED*`
     (`xhttp.IsSecretQueryKey`, case-insensitive).
   - The request itself is not changed: the entry works on a clone.
2. **The redaction moved to `internal/http/redact.go`.** Note 142 wrote it
   in `cmd/http-tracer.go` for the trace (`redactTraceHeaders`,
   `redactTraceQuery`, `redactAuthorization`). `internal/logger` cannot
   import `cmd`, so the functions moved, unchanged, to the `http` package
   as `RedactHeaders`, `RedactQuery`, `RedactAuthorization`, plus
   `IsSecretQueryKey` for the already parsed query of an audit entry. The
   trace calls them from there; their tests moved with them.

## Why

Lead A299 of the AIStor release notes, measured on aursu.15 (home KB
article `grid-locks/audit-records-internode-token.md`, exploit
`fork/test/exploits/audit-credentials/`):

- The grid routes `/minio/grid/v1` and `/minio/grid/lock/v1` are served
  through `adminMiddleware`, which audits them. The grid client sends
  `Authorization: Bearer <node token>`. The handler blocks for the life of
  the websocket, so the record is written when a connection closes (a node
  restart, a network break), by the accepting node.
- That token is signed HS512 with the root secret and valid for 100 years,
  and the storage REST API accepts it from anyone. Taken from the audit log
  after the issuing process had restarted, it read a private object's data
  from the other node (HTTP 200).
- The same entry copied the query: the signature of a presigned GET was in
  the audit log in clear, so the URL can be rebuilt and replayed while it is
  valid (up to 7 days). By the code, STS identity tokens sent in the query
  were too; only the STS handler filtered its own `Token` key.

Whoever reads the audit sink should see who did what, not hold the
credentials to do it again.

## Alternatives rejected

- **Stop auditing the grid routes** (the plan's first idea). It closes the
  token on that path only. The redaction in the entry closes it on every
  path, including any later route that carries the token, and the presigned
  signature on top. The grid records stay: they show when a node's
  connection ended.
- **Redact through `logger.AuditLog`'s filter keys.** The keys are passed
  per call site, so every caller (104 call sites in `cmd`) would have to
  name the headers, and a new handler would leak again until it did.
- **Drop `Authorization` from the entry whole.** The access key and the
  signed headers in it tell the audit reader who called; they are not
  secrets.
- **Keep two copies of the redaction (trace in `cmd`, audit in
  `internal`).** Two lists of secret keys drift apart.

## Tests

- `internal/logger/message/audit`: `TestToEntryRedactsCredentials` — a grid
  upgrade with the node token, a V4-signed request with a session token and
  an SSE-C key, a presigned GET, an STS web identity call in the query; the
  request's own headers stay unchanged. On `master` it fails on all seven
  values (token, signature, session token, SSE-C key, presigned signature,
  presigned session token, web identity token).
- `internal/http`: `TestRedactQuery`, `TestRedactHeaders` (moved from
  `cmd/http-tracer_test.go`, cases unchanged).
- media-gw, go1.27.5: `go build ./...`, `go vet` on the changed packages and
  `./cmd/`, `go test -race` on `./internal/http/` and
  `./internal/logger/...`, and on `./cmd/ -run 'Redact|Trace|HTTPStats|Audit'`;
  golangci-lint v2.15.0: 0 issues.
- Live: `fork/test/exploits/audit-credentials/e2e.sh`, aursu.15 against the
  branch (README): token values in clear 2 → 0, presigned signature 1 → 0,
  token replay HTTP 200 with the object's data → nothing to replay.
