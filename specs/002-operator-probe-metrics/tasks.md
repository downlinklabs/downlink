# Tasks: Operator-Emitted Probe Duration Histogram

**Input**: Design documents from `specs/002-operator-probe-metrics/`

**Spec**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md) | **Data model**: [data-model.md](./data-model.md) | **Contract**: [contracts/prometheus-metric-schema.md](./contracts/prometheus-metric-schema.md)

**Tests**: Constitution §III (Test-First) is NON-NEGOTIABLE. All reconciler test tasks MUST be written and confirmed failing (red) before the corresponding implementation tasks begin.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel with other [P] tasks (different files, no conflicts)
- **[Story]**: Which user story this task belongs to

---

## Phase 1: Setup

**Purpose**: Dependency promotion and histogram registration — required before any reconciler changes.

- [X] T001 Promote `github.com/prometheus/client_golang` from indirect to direct dependency in `operator/go.mod` by running `go get github.com/prometheus/client_golang/prometheus` from `operator/`
- [X] T002 Create `operator/internal/monitoring/metrics.go` — declare `probeHistogram *prometheus.HistogramVec` as a package-level var and register it with `ctrlmetrics.Registry` in an `init()` function; export a `NewProbeHistogram() prometheus.ObserverVec` accessor; use metric name `synthetic_test_duration_seconds`, help string `"End-to-end duration of synthetic test runs in seconds"`, label names `["test_name", "test_suite", "status", "environment"]`, and buckets `[1, 5, 10, 30, 60, 120, 300]`

**Checkpoint**: `operator/` builds without errors (`go build ./...`)

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Wire the histogram into the reconciler struct so test and implementation phases can reference it. Must complete before US1 tests can be written.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [X] T003 Add `ProbeHistogram prometheus.ObserverVec` field to `SyntheticTestRunReconciler` struct in `operator/internal/controller/synthetictestrun_controller.go`
- [X] T004 Update `operator/cmd/main.go` lines 221–226 to pass `ProbeHistogram: monitoring.NewProbeHistogram()` when constructing `SyntheticTestRunReconciler`; import `operator/internal/monitoring` package

**Checkpoint**: `go build ./...` and `make test` both pass (existing tests unaffected)

---

## Phase 3: User Story 1 — SRE Queries Probe Duration Percentiles (Priority: P1) 🎯 MVP

**Goal**: Histogram counter increases monotonically with each completed SyntheticTestRun so that `histogram_quantile(rate(...))` returns real values in Prometheus.

**Independent Test**: After two completed runs, `histogram_quantile(0.95, rate(synthetic_test_duration_seconds_bucket[10m]))` returns a non-NaN numeric value. See [quickstart.md](./quickstart.md) steps 2–6.

### Tests for User Story 1 ⚠️ Write first — confirm RED before T009

- [X] T005 [US1] Write failing Ginkgo test in `operator/internal/controller/synthetictestrun_controller_test.go`: given a completed Succeeded Workflow and a SyntheticTest, reconcile creates a SyntheticTestRun and observes exactly 1 sample in the `synthetic_test_duration_seconds` histogram under `status="passed"` — use a `*prometheus.HistogramVec` on a fresh `prometheus.NewRegistry()` and `prometheus/testutil` to gather and assert `_count == 1`
- [X] T006 [US1] Write failing Ginkgo test in `operator/internal/controller/synthetictestrun_controller_test.go`: given a completed Failed Workflow, reconcile observes 1 sample under `status="failed"` and 0 under `status="passed"`
- [X] T007 [US1] Write failing Ginkgo test in `operator/internal/controller/synthetictestrun_controller_test.go`: given a SyntheticTestRun that already has annotation `downlinklabs.io/probe-metric-observed: "true"`, re-reconciling the same Workflow does not increment the histogram count (count remains 1)
- [X] T008 [US1] Write failing Ginkgo test in `operator/internal/controller/synthetictestrun_controller_test.go`: given a Workflow with nil `FinishedAt`, reconcile completes without error and the histogram count remains 0

**Confirm**: Run `make test` from `operator/` — T005–T008 must FAIL before proceeding.

### Implementation for User Story 1

- [X] T009 [US1] Implement `observeProbeMetric` function in `operator/internal/controller/synthetictestrun_controller.go`: accept `ctx`, `client`, `run *gridv1alpha1.SyntheticTestRun`, `testName`, `testSuite`, `status`, `environment` string args; (1) return early if `run.Annotations["downlinklabs.io/probe-metric-observed"] == "true"`; (2) return early if `run.Status.FinishedAt == nil` or `run.Spec.StartedAt == nil`; (3) compute `duration = run.Status.FinishedAt.Sub(run.Spec.StartedAt.Time).Seconds()`; (4) call `r.ProbeHistogram.With(prometheus.Labels{...}).Observe(duration)`; (5) patch `downlinklabs.io/probe-metric-observed: "true"` annotation onto the run via `client.MergeFrom`
- [X] T010 [US1] Call `observeProbeMetric` from `SyntheticTestRunReconciler.Reconcile` in `operator/internal/controller/synthetictestrun_controller.go` after the status update (after `r.Status().Update(ctx, run)` succeeds), passing `testName`, `testSuite="unknown"`, `status` derived from `workflow.Status.Phase`, and `environment="unknown"` — label derivation from SyntheticTest labels is US2; use defaults here
- [X] T011 [US1] Run `make test` from `operator/` — confirm T005–T008 all pass GREEN

**Checkpoint**: User Story 1 fully functional. Histogram increments on each completed run; re-reconciliation is a no-op.

---

## Phase 4: User Story 2 — Developer Filters Probe Metrics by Environment (Priority: P2)

**Goal**: `environment` and `test_suite` label values on the histogram reflect the labels set on the parent `SyntheticTest` resource, defaulting to `"unknown"` when absent.

**Independent Test**: Create two SyntheticTests with different `downlinklabs.io/environment` label values, trigger runs for each, and verify Prometheus returns two separate `synthetic_test_duration_seconds_count` series with the correct `environment` label values.

### Tests for User Story 2 ⚠️ Write first — confirm RED before T015

- [X] T012 [US2] Write failing Ginkgo test in `operator/internal/controller/synthetictestrun_controller_test.go`: given a SyntheticTest with label `downlinklabs.io/environment: production`, after reconcile the histogram observation carries `environment="production"`
- [X] T013 [US2] Write failing Ginkgo test in `operator/internal/controller/synthetictestrun_controller_test.go`: given a SyntheticTest with no environment label, after reconcile the histogram carries `environment="unknown"`
- [X] T014 [US2] Write failing Ginkgo test in `operator/internal/controller/synthetictestrun_controller_test.go`: given a SyntheticTest with label `downlinklabs.io/test-suite: checkout-flows`, after reconcile the histogram carries `test_suite="checkout-flows"`

**Confirm**: Run `make test` — T012–T014 must FAIL before proceeding.

### Implementation for User Story 2

- [X] T015 [US2] In `SyntheticTestRunReconciler.Reconcile` in `operator/internal/controller/synthetictestrun_controller.go`, extract `environment` from `syntheticTest.Labels["downlinklabs.io/environment"]` (default `"unknown"` if absent) and `testSuite` from `syntheticTest.Labels["downlinklabs.io/test-suite"]` (default `"unknown"` if absent); pass both to `observeProbeMetric` replacing the `"unknown"` literals from T010
- [X] T016 [US2] Run `make test` from `operator/` — confirm T012–T014 all pass GREEN

**Checkpoint**: User Stories 1 and 2 both functional. Label values correctly propagate from SyntheticTest to histogram.

---

## Phase 5: User Story 3 — Zero-Config Metrics Exposure (Priority: P3)

**Goal**: The histogram appears on the operator's existing metrics endpoint with no extra configuration required.

**Independent Test**: `curl -k https://<operator-pod>:8443/metrics | grep synthetic_test_duration_seconds` returns histogram lines after at least one run completes. See [quickstart.md](./quickstart.md) step 4.

### Tests for User Story 3 ⚠️ Write first — confirm RED before T018

- [X] T017 [US3] Write failing Ginkgo test in `operator/internal/controller/synthetictestrun_controller_test.go` (or a new `metrics_test.go`): call `prometheus/testutil.GatherAndLint` on `ctrlmetrics.Registry` and assert that `synthetic_test_duration_seconds` appears with the correct type (`histogram`) and label schema — this validates the `init()` registration is correct and the metric is lint-clean

**Confirm**: Run `make test` — T017 must FAIL before proceeding.

### Implementation for User Story 3

- [X] T018 [US3] Verify `operator/internal/monitoring/metrics.go` registers `probeHistogram` with `ctrlmetrics.Registry` (from `sigs.k8s.io/controller-runtime/pkg/metrics`) — this should already be the case from T002; adjust if needed to pass T017
- [X] T019 [US3] Run `make test` from `operator/` — confirm T017 passes GREEN

**Checkpoint**: All three user stories functional. Histogram exposed on existing metrics endpoint with no new configuration.

---

## Phase 6: Polish & Cross-Cutting Concerns

**Purpose**: Remove the reporter's duplicate test-level emission (FR-010), restore dashboard queries, and update documentation.

- [X] T020 [P] Remove `testHistogram` field declaration, `new Histogram({name: "synthetic_test_duration_seconds", ...})` construction, and `this.testHistogram.labels(...).observe(result.duration / 1000)` call from `packages/synthetics/src/reporter/index.ts`; keep `stepHistogram`, `onStepEnd`, `gateway`, and the `gateway.pushAdd` call in `onTestEnd` (the push is still needed to flush step metrics)
- [X] T021 [P] Remove the `Histogram` import from `@prometheus-io/client` in `packages/synthetics/src/reporter/index.ts` if `testHistogram` was the only `Histogram` instance — verify `stepHistogram` still uses `Histogram` before removing
- [X] T022 Run `npm run build -w @downlink/synthetics` and `npm run test -w @downlink/synthetics` from repo root; confirm build and unit tests pass; commit updated `packages/synthetics/dist/`
- [X] T023 [P] Restore `histogram_quantile(rate(...))` queries in `grafana/dashboards/synthetic-tests.json` for panel 5 (Test Duration Percentiles) using the three queries from [contracts/prometheus-metric-schema.md](./contracts/prometheus-metric-schema.md) (p50, p95, p99); restore panel title to `"Test Duration Percentiles"`; update legend calcs back to `["mean", "max", "lastNotNull"]`
- [X] T024 [P] Update `CONTEXT.md` Observability by Default section — revise the two-histogram list to note that `synthetic_test_duration_seconds` is emitted by the operator (not the reporter) and `synthetic_step_duration_seconds` continues to be pushed by the reporter via Pushgateway
- [X] T025 [P] Update `decisions/0003-push-based-prometheus-metrics.md` — add a consequence noting that test-level duration metrics are now emitted by the operator directly, not via Pushgateway; reporter push covers step-level metrics only
- [X] T026 [P] Update `decisions/0004-playwright-reporter-for-instrumentation.md` — revise the consequence about avoiding duplicate metric source: clarify that `synthetic_test_duration_seconds` is now the operator's responsibility; reporter emits only `synthetic_step_duration_seconds`
- [X] T027 Run `make test` from `operator/` — confirm full suite still passes after all changes

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: No dependencies — start immediately
- **Foundational (Phase 2)**: Depends on Phase 1 — BLOCKS all user story phases
- **US1 (Phase 3)**: Depends on Phase 2 — write tests first (T005–T008), then implement (T009–T011)
- **US2 (Phase 4)**: Depends on Phase 3 complete — label derivation builds on the observation call added in US1
- **US3 (Phase 5)**: Can start after Phase 2 (metrics.go from T002 is the dependency) — may run alongside Phase 3/4
- **Polish (Phase 6)**: Depends on Phase 3 complete (reporter removal); other polish tasks [P] can run earlier

### Within Each User Story

```
Tests MUST be written and confirmed FAILING → Implementation → Tests confirmed PASSING
```

### Parallel Opportunities

Within Phase 1: T001 and T002 touch different files — can run in parallel.

Within Phase 2: T003 (reconciler struct) must precede T004 (main.go wiring).

Within Phase 3 tests: T005, T006, T007, T008 touch the same test file — write sequentially or as one batch commit.

Within Phase 6: T020, T021, T023, T024, T025, T026 all touch different files — all marked [P], run in parallel.

---

## Parallel Example: Phase 6 (Polish)

```
Simultaneously:
  Task T020+T021: packages/synthetics/src/reporter/index.ts
  Task T023:      grafana/dashboards/synthetic-tests.json
  Task T024:      CONTEXT.md
  Task T025:      decisions/0003-push-based-prometheus-metrics.md
  Task T026:      decisions/0004-playwright-reporter-for-instrumentation.md
Then sequentially:
  Task T022: npm build + test (depends on T020/T021)
  Task T027: make test   (depends on all operator changes)
```

---

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Complete Phase 1: Setup (T001–T002)
2. Complete Phase 2: Foundational (T003–T004)
3. Write tests Phase 3 (T005–T008) — confirm RED
4. Implement Phase 3 (T009–T010) — confirm GREEN (T011)
5. **STOP and VALIDATE**: histogram increments on runs; `histogram_quantile(rate(...))` returns real values
6. Ship US1 — the core SLO use case is unblocked

### Incremental Delivery

1. Setup + Foundational → operator builds
2. US1 → SRE can query duration percentiles (MVP!)
3. US2 → environment/test_suite label filtering works
4. US3 → confirmed zero-config exposure (likely already true after US1)
5. Polish → clean reporter, restored dashboard, updated docs

---

## Notes

- Constitution §III is non-negotiable: each test phase must produce a failing test run before the implementation phase starts. Do not skip the RED confirmation step.
- `prometheus.ObserverVec` is the interface type for the reconciler field — this enables substituting a test-registry-backed histogram in envtest specs without hitting the global registry.
- All Prometheus type references (`prometheus.HistogramVec`, `prometheus.Labels`, `ctrlmetrics.Registry`) live exclusively in `operator/internal/monitoring/`; the reconciler depends only on `prometheus.ObserverVec` (the interface) and `monitoring.NewProbeHistogram()` (the constructor).
- The annotation `downlinklabs.io/probe-metric-observed` is the idempotency signal; it must be set via `client.MergeFrom` patch (not a full update) to avoid clobbering the status subresource.
- After T020–T021 the reporter's `dist/` must be rebuilt and committed (T022); the constitution requires dist/ to be committed.
