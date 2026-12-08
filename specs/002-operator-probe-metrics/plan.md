# Implementation Plan: Operator-Emitted Probe Duration Histogram

**Branch**: `002-operator-probe-metrics` | **Date**: 2026-12-07 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/002-operator-probe-metrics/spec.md`

## Summary

Add a `synthetic_test_duration_seconds` histogram to the operator that observes probe duration on every terminal `SyntheticTestRun`, making `histogram_quantile(rate(...))` queries work in Grafana. The reporter's test-level histogram is removed to maintain a single authoritative source (FR-010). Step-level metrics (`synthetic_step_duration_seconds`) remain in the reporter unchanged.

## Technical Context

**Language/Version**: Go 1.26.1

**Primary Dependencies**:
- `sigs.k8s.io/controller-runtime v0.21.0` — operator framework; provides `metrics.Registry`
- `github.com/prometheus/client_golang v1.22.0` — promoted from indirect to direct dependency
- `github.com/argoproj/argo-workflows/v3` — Workflow types (already direct)
- `github.com/onsi/ginkgo/v2` + `github.com/onsi/gomega` — test framework (already in test deps)

**Storage**: Kubernetes etcd (via controller-runtime client); no external DB

**Testing**: Ginkgo v2 BDD + envtest (controller-runtime `envtest` package); `make test` runs the full suite

**Target Platform**: Kubernetes cluster (Linux, any cloud)

**Project Type**: Kubernetes operator (controller-runtime)

**Performance Goals**: Negligible — one `Observe()` call and one `Patch()` per terminal run. No latency impact on the reconcile loop.

**Constraints**:
- Must not add a new service, port, or Helm value (SC-003)
- Must be idempotent across controller restarts (SC-002)
- Constitution §III: tests written and verified red before implementation

**Scale/Scope**: One histogram observation per completed `SyntheticTestRun`; cardinality bounded by `test_name × status × environment × test_suite` combinations (expected: tens, not thousands)

## Constitution Check

| Principle | Status | Notes |
|-----------|--------|-------|
| I — Kubernetes-Native | ✅ | Metric registered at startup; observed in reconcile loop; no imperative state outside reconciler |
| II — Workflow Delegation | ✅ | Reconciler reads Workflow outcome; WorkflowBuilder is not touched |
| III — Test-First (NON-NEGOTIABLE) | ✅ REQUIRED | New reconciler paths must have failing tests before implementation. Tests in `synthetictestrun_controller_test.go`. |
| IV — GitOps Compatibility | ✅ | Label convention on `SyntheticTest` CRD is additive; no hidden defaults added |
| V — Observability by Default | ✅ | This feature extends the observability story; reporter step metrics are preserved |
| Single Responsibility | ✅ | Metric definitions live in `internal/monitoring/metrics.go`; reconciler calls exported `monitoring.RecordProbeDuration()` helper |
| Open/Closed | ✅ | Histogram registration is additive; existing reconciler control flow unchanged |
| Liskov Substitution | ✅ | No interface changes |
| Interface Segregation | ✅ | No new interfaces added |
| Dependency Inversion | ✅ | Histogram passed to reconciler via constructor (not constructed inside reconciler) |
| Self-Documenting Code | ✅ | No explanatory comments; names carry intent |

**Gate result**: PASS — no violations. Proceed to implementation.

## Project Structure

### Documentation (this feature)

```text
specs/002-operator-probe-metrics/
├── plan.md              ← this file
├── research.md          ← Phase 0 decisions
├── data-model.md        ← metric schema + label derivation
├── quickstart.md        ← end-to-end validation guide
├── contracts/
│   └── prometheus-metric-schema.md  ← stable metric contract
└── tasks.md             ← Phase 2 output (/speckit-tasks — not yet created)
```

### Source Code (repository root)

```text
operator/
├── internal/
│   ├── monitoring/
│   │   └── metrics.go                        ← NEW: histogram var + init() registration + RecordProbeDuration()
│   └── controller/
│       ├── synthetictestrun_controller.go    ← CHANGED: calls monitoring.RecordProbeDuration() + annotation patch
│       └── synthetictestrun_controller_test.go  ← CHANGED: new tests for metric emission + idempotency
├── cmd/
│   └── main.go                               ← CHANGED: inject ProbeHistogram from monitoring package
├── go.mod                                    ← CHANGED: promote prometheus/client_golang to direct dep

packages/synthetics/src/reporter/
├── index.ts                              ← CHANGED: remove testHistogram + onTestEnd push

grafana/dashboards/
└── synthetic-tests.json                  ← CHANGED: restore histogram_quantile(rate(...)) queries
```

**Structure Decision**: Dedicated `internal/monitoring/` package for all observability code — histogram declaration, `init()` registration, and exported `RecordProbeDuration()` helper. The reconciler imports from `monitoring` and does not depend on Prometheus types directly. This separates monitoring concerns from reconciler logic and follows the Operator SDK recommended pattern. (Decided 2026-12-07 via `/speckit-clarify`.)

## Complexity Tracking

No constitution violations. Table not applicable.
