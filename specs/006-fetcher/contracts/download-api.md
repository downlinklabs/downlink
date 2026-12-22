# Contract: Fetcher download API

Cluster-internal HTTP, served by `downlink-fetcher` on its ClusterIP Service. No Ingress is created (FR-017).

## `GET /v1/artifacts/{namespace}/{name}/{revision}.tar.gz?token={token}`

| Check, in order | Failure response |
|-----------------|------------------|
| `token` present and equal (constant-time) to `base64url(HMAC-SHA256(key, "{namespace}/{name}/{revision}"))` | `403 Forbidden`, empty body |
| SyntheticTest `{namespace}/{name}` exists and `{revision}` is in its `status.source.history` | `404 Not Found` |
| The entry's blob is present in the store | `404 Not Found` (re-preparation is queued) |

**Success** `200 OK`:
- `Content-Type: application/gzip`
- `Content-Length`
- `Digest: sha-256=<base64>` (matches `history[].digest`)
- `Cache-Control: no-store`
- Body: a deterministic tar.gz with a single top-level directory `tests/` holding the content at `path` (R4). Argo renames a lone top-level entry to the artifact path, so `/app/tests` is always a directory, even for a one-file source.

Rules:
- The token check comes first, so an unauthorised caller learns nothing about which artifacts or revisions exist.
- The server never logs query strings or tokens. Request logs record method, path, status, bytes and duration.
- `HEAD` is supported with the same checks.

## `GET /healthz`, `GET /readyz`

`readyz` is ready once the store is writable and the SyntheticTest informer has synced. It does **not** wait for re-preparation after a restart, so downloads during that window return 404 (spec edge case).

## `GET /metrics`

Served on a separate port (`:8081`), not the download port. Contents: [metrics.md](metrics.md).

## Configuration flags

| Flag | Default | Chart value |
|------|---------|-------------|
| `--bind-address` | `:8080` | — |
| `--metrics-bind-address` | `:8081` | — |
| `--data-dir` | `/var/lib/downlink-fetcher` | `fetcher.persistence.*` |
| `--poll-interval` | `1m` | `fetcher.pollInterval` |
| `--pull-timeout` | `2m` | `fetcher.pullTimeout` |
| `--public-url` | `http://<fullname>-fetcher.<ns>.svc:8080` | derived from the release |
| `--signing-key-secret` | `downlink-fetcher-signing` | `<fullname>-fetcher-signing`, created by the fetcher on first start |
| `--namespace` | `$POD_NAMESPACE` | downward API |
