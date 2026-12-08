# Research: Operator-Emitted Probe Duration Histogram

## Decision 1: Custom metric registration in controller-runtime

**Decision**: Register the histogram using `sigs.k8s.io/controller-runtime/pkg/metrics` Registry via a package-level `init()` function in a new `operator/internal/monitoring/metrics.go` file. Export a `NewProbeHistogram() prometheus.ObserverVec` accessor so `main.go` can inject the histogram into the reconciler struct without importing Prometheus types in the reconciler package.

**Rationale**: controller-runtime exposes a `metrics.Registry` variable (type `*prometheus.Registry`) that is wired to the metrics server endpoint. Any metric registered here is automatically scraped alongside built-in controller-runtime metrics with no additional configuration. The pattern of registering in `init()` is idiomatic in the Go Prometheus ecosystem and ensures registration happens before `main()` starts the manager. A dedicated `internal/monitoring/` package separates observability concerns from reconciler logic (Operator SDK best practice), making future metric additions self-contained and easy for non-reconciler maintainers to discover.

**Alternatives considered**:
- Register in `SetupWithManager`: works but requires the reconciler to own metric state, conflating concerns.
- Use a separate HTTP server: adds an unnecessary second port and service, violating the zero-config constraint (SC-003).
- Place `metrics.go` in `internal/controller/`: simpler but conflates reconciler and monitoring concerns; makes future metric additions harder to discover.

**Dependency change**: `prometheus/client_golang` is currently an indirect dependency (`go.mod` line ~54). It must be promoted to a direct dependency by importing `github.com/prometheus/client_golang/prometheus` in a production file (not just test code).

---

## Decision 2: Idempotency — preventing double observation

**Decision**: Track metric emission using the annotation `downlinklabs.io/probe-metric-observed: "true"` on the `SyntheticTestRun` object. The reconciler checks for this annotation before observing; if present, it skips observation and proceeds to the status update. The annotation is added via a Patch immediately after the histogram observe call.

**Rationale**:
- The reconciler fires every time the Workflow's status changes. For a completed Workflow, controller restarts will re-enqueue it. Without a durable gate, each restart causes a double-count.
- Checking `run.Status.Phase` is unreliable: the first reconcile creates the run but crashes between the `Create` call and the status update. On retry, the run exists but phase is empty — no annotation would trigger a double observation incorrectly.
- Checking `errors.IsAlreadyExists` is insufficient: the annotation is durable across restarts; the in-process create/fetch distinction is not.

**Alternatives considered**:
- Add a boolean field to `SyntheticTestRunStatus`: requires a CRD schema change and regeneration of deepcopy code. The annotation approach is lighter.
- Use a finalizer: overkill — finalizers are designed for cleanup on deletion, not observation tracking.

---

## Decision 3: `environment` and `test_suite` label sourcing

**Decision**: Read `downlinklabs.io/environment` and `downlinklabs.io/test-suite` from the parent `SyntheticTest`'s metadata labels. Default both to `"unknown"` if absent.

**Rationale**: These are K8s label conventions, not CRD spec fields. They require no CRD schema change and no deepcopy regeneration. Any existing `SyntheticTest` without the labels will produce `environment="unknown"` without error, maintaining backwards compatibility.

**Alternatives considered**:
- Add `environment` and `testSuite` fields to `SyntheticTestSpec`: semantically cleaner but requires a CRD schema bump. Deferred to a future minor version.
- Derive `test_suite` from namespace: confuses deployment topology with test grouping.

---

## Decision 4: Reporter `synthetic_test_duration_seconds` removal

**Decision**: Remove the `testHistogram` and its `onTestEnd` observation from `packages/synthetics/src/reporter/index.ts`. Retain `stepHistogram` and `onStepEnd`. Update `CONTEXT.md` and ADR-0003/0004 to reflect the new authoritative source for test-level duration metrics.

**Rationale**: FR-010 requires exactly one authoritative source. The operator-emitted histogram gives accurate wall-clock duration from Argo Workflow timestamps, which is more reliable than Playwright's internal timer (Playwright duration excludes browser startup; Argo duration includes the full pod lifecycle). The step histogram cannot be replaced by the operator (the operator does not see step-level data) so it stays in the reporter.

**Consequence for dashboard**: The Grafana dashboard panels using `_sum/_count` ratios can be restored to `histogram_quantile(rate(...))` queries once the operator-emitted histogram is live.

---

## Decision 5: Bucket boundaries

**Decision**: Use `[1, 5, 10, 30, 60, 120, 300]` seconds — matching the existing reporter `TEST_BUCKETS` constant.

**Rationale**: Maintaining the same boundaries as the reporter ensures that any transition period where both sources are active produces compatible data. Users comparing historical Pushgateway data to new operator data will see the same bucket boundaries.
