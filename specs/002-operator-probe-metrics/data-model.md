# Data Model: Operator-Emitted Probe Duration Histogram

## ProbeHistogram (new, operator/internal/controller/metrics.go)

A package-level Prometheus histogram registered with the controller-runtime metrics registry.

| Attribute       | Value                                                       |
|-----------------|-------------------------------------------------------------|
| Metric name     | `synthetic_test_duration_seconds`                           |
| Metric type     | Histogram                                                   |
| Label names     | `test_name`, `test_suite`, `status`, `environment`          |
| Bucket bounds   | `[1, 5, 10, 30, 60, 120, 300]` (seconds)                   |
| Registry        | `sigs.k8s.io/controller-runtime/pkg/metrics`.Registry      |
| Registration    | `init()` function; panics on duplicate registration at startup |

### Label value derivation

| Label         | Source                                                                              | Default     |
|---------------|-------------------------------------------------------------------------------------|-------------|
| `test_name`   | `SyntheticTestRun.Spec.Name`                                                        | (required, never empty) |
| `test_suite`  | Parent `SyntheticTest` label `downlinklabs.io/test-suite`                           | `"unknown"` |
| `status`      | `"passed"` when `workflow.Status.Phase == Succeeded`; `"failed"` for all other terminal phases | (always set) |
| `environment` | Parent `SyntheticTest` label `downlinklabs.io/environment`                          | `"unknown"` |

### Observation value

`duration = SyntheticTestRun.Status.FinishedAt − SyntheticTestRun.Spec.StartedAt` (seconds, float64)

Observation is skipped if either timestamp is nil.

---

## SyntheticTestRun (existing CRD — annotation addition only)

No schema change. One new annotation written by the reconciler:

| Annotation key                              | Value    | Purpose                                      |
|---------------------------------------------|----------|----------------------------------------------|
| `downlinklabs.io/probe-metric-observed`     | `"true"` | Idempotency gate — prevents double observation across controller restarts |

The annotation is set via a Merge Patch on the SyntheticTestRun's metadata immediately after the histogram observe call. Subsequent reconciles skip observation if this annotation is present.

**State transition** (relevant to idempotency):

```
Run created (no annotation)
  → reconciler observes histogram
  → reconciler patches annotation onto run
  → Run has annotation "downlinklabs.io/probe-metric-observed: true"
  → future reconciles skip observation
```

---

## SyntheticTest (existing CRD — new label convention only)

No schema change. Two new metadata label keys become meaningful to the operator:

| Label key                            | Consumed by              | Example value     |
|--------------------------------------|--------------------------|-------------------|
| `downlinklabs.io/environment`        | ProbeHistogram labelling | `production`      |
| `downlinklabs.io/test-suite`         | ProbeHistogram labelling | `checkout-flows`  |

These labels are written by the user (or GitOps tooling) on the `SyntheticTest` manifest. The operator reads them; it does not set them.

---

## Reporter change (packages/synthetics/src/reporter/index.ts)

The `testHistogram` (`synthetic_test_duration_seconds`) and its `onTestEnd` observation are removed. The `stepHistogram` (`synthetic_step_duration_seconds`) and `onStepEnd` observation are retained unchanged.

After this change, the reporter pushes only `synthetic_step_duration_seconds` to the Pushgateway.
