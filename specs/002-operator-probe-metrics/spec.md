# Feature Specification: Operator-Emitted Probe Duration Histogram

**Feature Branch**: `002-operator-probe-metrics`

**Created**: 2026-12-07

**Status**: Draft

**Input**: User description: "Implement a histogram metric for test runs emitted through the operator"

## User Scenarios & Testing *(mandatory)*

### User Story 1 — SRE queries probe duration percentiles over time (Priority: P1)

An SRE opens a Grafana dashboard and uses `histogram_quantile(rate(...))` to view p50/p95/p99 probe duration trends across the last 24 hours. Because the operator is a long-running process whose histogram counters increase monotonically with every completed SyntheticTestRun, the rate function returns real values and the chart renders without NaN gaps — even when probes run only once every 5 minutes.

**Why this priority**: This is the core functional gap. The existing reporter-emitted histogram resets each Playwright run and cannot support rate-based percentile queries. This user story delivers the first working time-series probe performance dashboard.

**Independent Test**: Can be fully tested by deploying the operator to a cluster, running a SyntheticTest twice, waiting for Prometheus to scrape two different counter values, and querying `histogram_quantile(0.95, rate(synthetic_test_duration_seconds_bucket[10m]))` — the result must be a numeric value, not NaN.

**Acceptance Scenarios**:

1. **Given** two or more SyntheticTestRuns have completed for the same test, **When** a user queries `histogram_quantile(0.95, rate(synthetic_test_duration_seconds_bucket{test_name="..."}[10m]))` in Prometheus, **Then** the result is a numeric duration value, not NaN or an empty series.
2. **Given** a SyntheticTestRun completes with status Succeeded, **When** the operator's `/metrics` endpoint is scraped, **Then** `synthetic_test_duration_seconds_bucket` and `synthetic_test_duration_seconds_count` have increased by 1 for the matching label set.
3. **Given** a SyntheticTestRun completes with status Failed, **When** the operator's `/metrics` endpoint is scraped, **Then** the observation appears under `status="failed"` labels, not `status="passed"`.

---

### User Story 2 — Developer filters probe metrics by environment (Priority: P2)

A developer has probes running in both staging and production namespaces. They want to query `synthetic_test_duration_seconds{environment="production"}` to see only production probe health without manually constructing namespace-scoped queries. The `environment` label value is configured on the `SyntheticTest` resource so the operator can read and attach it to every histogram observation.

**Why this priority**: Without the `environment` label, all probes are lumped together in Grafana; the existing dashboard variable for environment stops working. This is required for the dashboard to match current metrics schema.

**Independent Test**: Can be fully tested by creating two SyntheticTests with different `environment` label values and verifying that Prometheus returns two separate series for `synthetic_test_duration_seconds_count` with matching `environment` label values.

**Acceptance Scenarios**:

1. **Given** a `SyntheticTest` with label `downlinklabs.io/environment: production`, **When** a run completes, **Then** `synthetic_test_duration_seconds_count{environment="production"}` increases and `synthetic_test_duration_seconds_count{environment="staging"}` does not.
2. **Given** a `SyntheticTest` with no environment label, **When** a run completes, **Then** the histogram observation carries `environment="unknown"`.

---

### User Story 3 — Cluster Operator validates metrics are exposed without extra config (Priority: P3)

A Cluster Operator installs Downlink via Helm and expects the operator's existing `/metrics` endpoint (already used for controller-runtime internal metrics) to also expose `synthetic_test_duration_seconds`. No additional service, sidecar, or configuration is required beyond enabling the metrics server address.

**Why this priority**: Adding a new dependency or config surface would break GitOps reproducibility (Constitution §IV). The existing metrics server already exists; this story validates zero-config discoverability.

**Independent Test**: Can be fully tested by confirming `curl http://<operator-pod>:<metrics-port>/metrics | grep synthetic_test_duration_seconds` returns histogram lines after at least one run completes.

**Acceptance Scenarios**:

1. **Given** the operator is deployed with `--metrics-bind-address=:8443` (or any non-zero address), **When** a run completes and Prometheus scrapes the operator pod, **Then** `synthetic_test_duration_seconds_*` lines appear in the scrape output alongside existing controller-runtime metrics.
2. **Given** the operator is deployed with metrics disabled (`--metrics-bind-address=0`), **When** a run completes, **Then** no errors occur — metric registration is a no-op, not a panic.

---

### Edge Cases

- What happens when `FinishedAt` is nil (run still in progress or crashed before completion)? The reconciler must not observe a duration of zero; it must skip metric emission for incomplete runs.
- What happens when `StartedAt` is also nil? The duration computation must be skipped entirely; zero or negative durations must never be observed.
- What happens when the same SyntheticTestRun is reconciled multiple times (controller retry after transient error)? The histogram must not double-count a single run. The reconciler must guard against observing a run that has already been recorded.
- What happens when two SyntheticTests have the same `test_name` label in different namespaces? The `environment` label (or namespace) must disambiguate them in the metric cardinality.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The operator MUST register a `synthetic_test_duration_seconds` histogram with the controller-runtime metrics registry at startup, using the same bucket boundaries already used by the reporter (`[1, 5, 10, 30, 60, 120, 300]` seconds).
- **FR-002**: The operator MUST observe one duration sample in the histogram each time a SyntheticTestRun transitions to a terminal phase (Succeeded or Failed), using the wall-clock duration computed from `StartedAt` to `FinishedAt`.
- **FR-003**: Each histogram observation MUST carry the labels `test_name`, `test_suite`, `status`, and `environment`, matching the label schema used by the reporter histogram.
- **FR-004**: `test_name` MUST be derived from the SyntheticTestRun's `spec.name` field.
- **FR-005**: `status` MUST be `"passed"` for Succeeded phase and `"failed"` for Failed or any other terminal phase, matching the values used by the updated reporter status mapping.
- **FR-006**: `environment` MUST be read from the `downlinklabs.io/environment` label on the parent `SyntheticTest` resource; if absent, it MUST default to `"unknown"`.
- **FR-007**: `test_suite` MUST be read from the `downlinklabs.io/test-suite` label on the parent `SyntheticTest` resource; if absent, it MUST default to `"unknown"`.
- **FR-008**: The operator MUST NOT observe the same SyntheticTestRun twice; re-reconciliation of an already-terminal run MUST be a no-op for the histogram.
- **FR-009**: The histogram MUST be exposed on the operator's existing metrics server endpoint with no additional configuration required.
- **FR-010**: The operator MUST NOT emit `synthetic_test_duration_seconds` from the reporter path in addition to the operator path; there MUST be exactly one authoritative source for this metric per cluster.

### Key Entities

- **SyntheticTestRun**: The Kubernetes CR recording a single execution. Provides `spec.name` (test name), `status.phase`, `spec.startedAt`, `status.finishedAt`.
- **SyntheticTest**: The parent CR. Carries `downlinklabs.io/environment` and `downlinklabs.io/test-suite` labels that propagate to histogram label values.
- **ProbeHistogram**: The in-process `synthetic_test_duration_seconds` histogram registered with the controller-runtime metrics registry. Singleton; registered once at startup, observed on each terminal reconcile.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: After two or more SyntheticTestRun completions for the same test, `histogram_quantile(0.95, rate(synthetic_test_duration_seconds_bucket[10m]))` returns a numeric value (not NaN) in Prometheus.
- **SC-002**: The `synthetic_test_duration_seconds_count` for a given test name increases by exactly 1 for each completed SyntheticTestRun, with no double-counting across controller retries.
- **SC-003**: Probe metrics appear in the operator's existing metrics scrape output without any new service, sidecar, or configuration beyond what a standard Helm install provides.
- **SC-004**: The `environment` label on probe metrics matches the value set on the `SyntheticTest` resource for 100% of observed runs.
- **SC-005**: All new reconciler paths are covered by envtest-based tests that first fail (red) before the implementation is written (Constitution §III compliance).

## Assumptions

- The operator's metrics server is enabled in production deployments; a non-zero `--metrics-bind-address` is the standard Helm chart default.
- The `downlinklabs.io/environment` label convention is new; existing SyntheticTests without it will emit `environment="unknown"` without error.
- The `downlinklabs.io/test-suite` label convention is similarly new; existing SyntheticTests without it will emit `test_suite="unknown"` without error.
- The reporter continues to emit `synthetic_step_duration_seconds` (step-level) via Pushgateway; the operator does not replace step-level metrics.
- The reporter's emission of `synthetic_test_duration_seconds` via Pushgateway will be removed or disabled as part of this feature to prevent duplicate metric sources (FR-010).
- Double-count protection is achievable using the existing `SyntheticTestRun` status as the idempotency signal — a run that already has a terminal phase set in the K8s store will not trigger a second observation.
- Monitoring code (histogram declaration, registration, and future metric helpers) lives in a dedicated `operator/internal/monitoring/` package; the reconciler calls exported functions from that package rather than referencing Prometheus types directly.

## Clarifications

### Session 2026-12-07

- Q: Where should the operator's monitoring code — the histogram declaration, registration, and any future metric helpers — live within the project structure? → A: `operator/internal/monitoring/` — a dedicated internal monitoring package; the reconciler imports `monitoring.RecordProbeDuration(...)` and similar helpers rather than depending on Prometheus types directly.
