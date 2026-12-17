# Contract: metrics

## New: `synthetic_source_fetch_failures_total`

| Property | Value |
|----------|-------|
| Type | Counter |
| Emitted by | Operator (`SyntheticTestRunReconciler`), on the operator metrics endpoint |
| Help | `Synthetic test runs that ended because their test source could not be fetched` |
| Labels | `test_name`, `test_suite`, `environment`, `source_type`, `reason` |
| Increments | Exactly once per SyntheticTestRun that ends in `SourceFetchFailed` |

`test_name`, `test_suite` and `environment` use the same values and `unknown` defaults as `synthetic_test_duration_seconds`, so the two can be joined. `source_type` is `git`, `bucket` or `oci`. `reason` is a value from the fixed set. There is no revision or message label.

## Changed: `synthetic_test_duration_seconds`

Not observed for runs in `SourceFetchFailed`. Behaviour for `Succeeded`, `Failed` and `Error` runs is unchanged, including `status="passed"` / `status="failed"`.

## Unchanged

`synthetic_step_duration_seconds` (pushed by the reporter): a fetch-failed run never starts the test step, so nothing is pushed.

## Recommended alerts (documented, not shipped as resources)

```yaml
# Developer-facing: unaffected by storage outages.
- alert: SyntheticTestFailing
  expr: sum by (test_name, environment) (increase(synthetic_test_duration_seconds_count{status="failed"}[15m])) > 0
  labels: { severity: page }

# Operator-facing: storage or credentials problem. Ticket, don't page, by default.
- alert: SyntheticTestSourceFetchFailing
  expr: sum by (source_type, reason) (increase(synthetic_source_fetch_failures_total[15m])) > 0
  labels: { severity: ticket }
```
