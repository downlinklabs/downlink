# Contract: synthetic_test_duration_seconds Metric Schema

This document defines the stable Prometheus metric contract that Grafana dashboards, alerting rules, and SLO definitions depend on. Changes to this schema are breaking changes requiring a MAJOR version bump.

## Metric: `synthetic_test_duration_seconds`

**Type**: Histogram  
**Authority**: Operator (`SyntheticTestRunReconciler`) — single authoritative source per cluster  
**Scrape target**: Operator pod metrics endpoint  

### Exposed time series

```
synthetic_test_duration_seconds_bucket{test_name, test_suite, status, environment, le}
synthetic_test_duration_seconds_sum{test_name, test_suite, status, environment}
synthetic_test_duration_seconds_count{test_name, test_suite, status, environment}
```

### Label schema

| Label         | Type   | Values                                  | Notes                                       |
|---------------|--------|-----------------------------------------|---------------------------------------------|
| `test_name`   | string | any                                     | Matches `SyntheticTest` resource name       |
| `test_suite`  | string | any, or `"unknown"`                     | From `downlinklabs.io/test-suite` label     |
| `status`      | enum   | `"passed"`, `"failed"`                  | Maps Argo `Succeeded` → `passed`, all other terminal → `failed` |
| `environment` | string | any, or `"unknown"`                     | From `downlinklabs.io/environment` label    |
| `le`          | float  | `1`, `5`, `10`, `30`, `60`, `120`, `300`, `+Inf` | Standard histogram bucket boundary |

### Bucket boundaries

`[1, 5, 10, 30, 60, 120, 300]` seconds.

Observations exceeding 300 seconds fall in the `+Inf` bucket.

### Observation value

Wall-clock duration in seconds (float64): `FinishedAt − StartedAt` from the `SyntheticTestRun` resource.

### Idempotency guarantee

Each `SyntheticTestRun` is counted exactly once, regardless of controller restarts or reconcile retries. The `downlinklabs.io/probe-metric-observed: "true"` annotation on the run is the idempotency signal.

---

## Removed metric source

`synthetic_test_duration_seconds` previously appeared in Pushgateway output from the `@downlink/synthetics` Playwright reporter. That emission has been removed. Only step-level metrics (`synthetic_step_duration_seconds`) continue to be pushed via Pushgateway.

---

## Recommended Grafana queries

### Pass rate (stat panel)
```promql
sum(synthetic_test_duration_seconds_count{environment=~"$environment",test_suite=~"$test_suite",test_name=~"$test_name",status="passed"})
/
sum(synthetic_test_duration_seconds_count{environment=~"$environment",test_suite=~"$test_suite",test_name=~"$test_name"})
```

### Duration p95 (time series)
```promql
histogram_quantile(0.95,
  sum by (le, test_name) (
    rate(synthetic_test_duration_seconds_bucket{
      environment=~"$environment",
      test_suite=~"$test_suite",
      test_name=~"$test_name"
    }[10m])
  )
)
```

### Total runs (stat panel)
```promql
sum(synthetic_test_duration_seconds_count{environment=~"$environment",test_suite=~"$test_suite",test_name=~"$test_name"})
```
