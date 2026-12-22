---
title: Fetch failures
description: How downlink tells a test source it could not fetch apart from a failing test, and what to alert on.
---

When a `SyntheticTest` reads its tests from git, object storage or an OCI registry, downlink fetches them at the start of every run. If that fetch fails, no test runs. downlink records this as a **fetch failure**, not as a test failure.

This matters most when a shared storage backend goes down or its credentials expire. Every test that reads from it fails to fetch at the same moment. Without the distinction, that would look like every monitored application going down at once.

## The `SourceFetchFailed` phase

A `SyntheticTestRun` ends in one of these phases:

| Phase | Meaning |
|-------|---------|
| `Succeeded` | The tests ran and passed. |
| `Failed` / `Error` | The tests ran (or tried to) and did not pass. |
| `SourceFetchFailed` | The test source could not be fetched. The tests never started. |

A run in `SourceFetchFailed`:

- has a reason and a message in `status.fetchFailure`;
- has no `status.source.revision`, because no test code was placed;
- is **not** recorded in `synthetic_test_duration_seconds`, so it never counts as a failed probe;
- is counted in `synthetic_source_fetch_failures_total`.

The parent `SyntheticTest`'s `status.lastRunPhase` shows `SourceFetchFailed` when the latest run ended that way.

Inline tests are stored in the cluster, not fetched, so inline runs never end in `SourceFetchFailed`.

Git sources are pulled by the [fetcher](/guides/fetcher/) before any run starts. Problems with the repository, ref or path are reported on the SyntheticTest's `SourceReady` condition, not as failed runs. A git run only ends in `SourceFetchFailed` when it cannot download its prepared tests from the fetcher.

:::caution
If you have scripts or dashboards that treat any phase other than `Succeeded` as a test failure, update them to handle `SourceFetchFailed` separately. Otherwise a storage outage will look like an application outage again.
:::

## Reasons

| Reason | What it usually means |
|--------|-----------------------|
| `Unauthorized` | Credentials are missing, expired, or lack permission (HTTP 401/403, `AccessDenied`, authentication required). |
| `NotFound` | The repository, ref, bucket, object or artifact does not exist. |
| `Timeout` | The fetch did not complete in time. |
| `Unreachable` | The storage endpoint cannot be reached: DNS failure, connection refused, no route. |
| `InvalidBundle` | Content was fetched but is not a usable test bundle, for example a corrupt archive. |
| `UnsupportedMediaType` | The content's media type is not one the source accepts (OCI artifacts). |
| `Unknown` | The fetch failed but no more specific reason could be determined. Check the message. |

The message is a short description of the failure. downlink strips credentials, URL query strings (such as presigned URL signatures) and secret-looking `key=value` pairs from it, and limits it to 1024 bytes.

## Reading a fetch failure

From the cluster:

```sh
kubectl get synthetictestrun <run> -o jsonpath='{.status.phase}{"\n"}{.status.fetchFailure}{"\n"}'
# SourceFetchFailed
# {"message":"init: Error (exit code 64): artifact tests failed to load: The specified key does not exist.","reason":"NotFound"}
```

From the API server, every run includes `fetchFailureReason` and `fetchFailureMessage`. Both are `null` unless the phase is `SourceFetchFailed`:

```sh
curl -s -H "Authorization: Bearer $API_KEY" \
  "$DOWNLINK_API/api/v1/runs/<namespace>/<run>" \
  | jq '{phase, fetchFailureReason, fetchFailureMessage}'
```

## The fetch failure metric

The operator exposes a counter on its metrics endpoint:

```text
synthetic_source_fetch_failures_total{test_name, test_suite, environment, source_type, reason}
```

It increases by one for each run that ends in `SourceFetchFailed`. `test_name`, `test_suite` and `environment` match the labels on `synthetic_test_duration_seconds`, so you can join the two.

## Recommended alerting

By default, **alert on test failures, not on fetch failures.**

- Test failures mean the user path you are monitoring is broken. Page the team that owns it.
- Fetch failures mean downlink could not get the tests. The application may be fine. Send these to whoever owns the storage and credentials, as a ticket rather than a page.

```yaml
groups:
  - name: downlink
    rules:
      # Developer-facing. Fetch failures never reach this metric.
      - alert: SyntheticTestFailing
        expr: sum by (test_name, environment) (increase(synthetic_test_duration_seconds_count{status="failed"}[15m])) > 0
        labels:
          severity: page

      # Operator-facing: a storage backend or credential problem.
      - alert: SyntheticTestSourceFetchFailing
        expr: sum by (source_type, reason) (increase(synthetic_source_fetch_failures_total[15m])) > 0
        labels:
          severity: ticket
        annotations:
          summary: "{{ $labels.source_type }} test sources failing to fetch ({{ $labels.reason }})"
```

Grouping the fetch alert by `source_type` and `reason` turns an outage that affects hundreds of tests into a single alert, such as `bucket` / `Unreachable`.

Because a fetch-failed run records no test result, a test that fails to fetch for a long time stops producing probe data. If that gap matters for a critical path, add an `absent_over_time` alert on its probe metric, or alert on fetch failures for that test specifically.
