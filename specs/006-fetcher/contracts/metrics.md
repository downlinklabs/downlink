# Contract: Fetcher metrics

Exposed by `downlink-fetcher` on `:8081/metrics`. These names and labels are stable.

| Metric | Type | Labels | Increments / value |
|--------|------|--------|--------------------|
| `downlink_fetcher_checks_total` | counter | `source_type`, `outcome` (`unchanged`, `updated`, `Unauthorized`, `NotFound`, `Unreachable`, `Timeout`, `Unknown`) | Once per **source key** check, not per artifact. With 10 tests sharing a key, one check per interval adds 1. |
| `downlink_fetcher_pulls_total` | counter | `source_type`, `outcome` (`success` or a reason) | Once per content download from the host (new revision or re-preparation). |
| `downlink_fetcher_revision_age_seconds` | gauge | `namespace`, `test_name` | `now - last successful check` for each external-source SyntheticTest (held in memory, not in status). Grows while checks fail. |
| `downlink_fetcher_download_requests_total` | counter | `code` (`200`, `403`, `404`, `5xx`) | Each request to the download endpoint. |
| `downlink_fetcher_store_bytes` | gauge | — | Total size of stored blobs. |

**Forbidden labels**: revision, digest, URL, ref, path, message (FR-021).

The run-level `synthetic_source_fetch_failures_total{source_type="git",reason}` (005) is unchanged. It counts runs that could not download, and these metrics count pulls.

## Suggested alerts (go in the docs)

```yaml
- alert: DownlinkSourceStale
  expr: downlink_fetcher_revision_age_seconds > 900
  for: 5m
  labels: { severity: warning }
  annotations: { summary: "{{ $labels.namespace }}/{{ $labels.test_name }} source not refreshed for 15m" }
- alert: DownlinkSourceServerDown
  expr: sum(rate(synthetic_source_fetch_failures_total{reason="Unreachable"}[5m])) > 0
  for: 5m
```
