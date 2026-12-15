# Contract: API server run responses

Applies to `GET /api/v1/tests/{namespace}/{name}/runs` (each item) and `GET /api/v1/runs/{namespace}/{name}`.

## Additive fields

```json
{
  "cluster": "prod-eu",
  "namespace": "checkout",
  "name": "checkout-probe-1734170400",
  "testName": "checkout-probe",
  "phase": "Failed",
  "startedAt": "2026-12-14T10:00:00Z",
  "finishedAt": "2026-12-14T10:02:11Z",
  "artifactUrl": "s3://synthetics/checkout-probe-1734170400/playwright-report",
  "message": null,
  "sourceType": "inline",
  "sourceRevision": "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
}
```

| Field | Type | Null when |
|-------|------|-----------|
| `sourceType` | `"inline" \| "git" \| "bucket" \| "oci"` | the run has no `status.source` (pre-upgrade run) |
| `sourceRevision` | string (full, never truncated) | the run has no `status.source`, or its revision is empty |

Both fields are always present in the response, either as a value or as `null`, matching how `artifactUrl` and `message` are handled today. Existing fields are unchanged.
