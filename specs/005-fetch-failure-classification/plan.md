# Implementation Plan: Classify Fetch Failures Separately from Test Failures

**Branch**: `005-fetch-failure-classification` | **Date**: 2026-12-14 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/005-fetch-failure-classification/spec.md`

## Summary

A run whose test source could not be fetched ends in a new terminal phase, `SourceFetchFailed`, with `status.fetchFailure.{reason,message}` from a fixed set of seven reasons. One pure classifier in the run reconciler recognises a fetch failure through three channels: a reported `source-fetch-reason` output parameter, a failed `fetch-source` step, or an Argo input-artifact error on the `run` pod (research R1). Reasons are inferred from Argo messages by a data table pinned to captured fixtures (R3). Messages are sanitised (R7). Fetch-failed runs skip the probe histogram, increment a new `synthetic_source_fetch_failures_total{test_name,test_suite,environment,source_type,reason}` counter (R6), and always have an empty revision (R5). The API server projects the reason and message. Docs add alerting guidance; ADR 0011 gains the reporting contract. Inline never produces a fetch failure (R8); the mechanism is exercised with hand-written Workflows until #18–#20 ship.

## Technical Context

**Language/Version**: Go 1.26 (operator, API server)

**Primary Dependencies**: controller-runtime v0.21.0, argo-workflows/v3 v3.7.14 (types), prometheus/client_golang

**Storage**: Kubernetes API (CRD status)

**Testing**: Ginkgo/Gomega with envtest (operator), table-driven unit tests for classifier/reason table/sanitiser against captured Argo message fixtures, `go test` (API server)

**Target Platform**: Kubernetes with Argo Workflows v3.7

**Project Type**: Kubernetes operator + HTTP API server (Go workspace: `operator/`, `api/`)

**Performance Goals**: No extra API calls on the run reconcile path; classification is a scan of Workflow node status already in memory.

**Constraints**: Additive CRD change only (v1alpha1, MINOR release). `WorkflowBuilder` interface and inline CronWorkflow output unchanged. No raw Argo text containing secrets reaches status or API.

**Scale/Scope**: One new status struct, one new phase value, one counter (cardinality tests × source types × 7), two API fields, one docs page, ADR 0011 amendment.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Notes |
|-----------|--------|-------|
| I. Kubernetes-Native | ✅ | Reason lives in SyntheticTestRun status; written only in the run reconcile loop. |
| II. Workflow Delegation | ✅ | Fetchers report through Argo (output parameters, template names, artifact errors). The reconciler reads Workflow status; it does not run or retry fetches. |
| III. Test-First | ✅ | Failing tests first: classifier channel/precedence tables, reason table against fixtures, sanitiser, envtest for phase/fetchFailure/revision/counter/no probe observation/lastRunPhase, API projection and trigger. |
| IV. GitOps Compatibility | ✅ | No new spec fields. Status only. |
| V. Observability by Default | ✅ | Both mandated histograms unchanged in definition. Adds a counter; fetch-failed runs are excluded from the probe histogram because no test ran. |
| Single Responsibility | ✅ | `classifyFetchFailure`, `reasonFromMessage`, `sanitiseFetchMessage` are pure functions in their own file. Reconciler only sequences them. |
| Open/Closed | ✅ | New fetchers add fixtures and table rows (data), not branches. Reporting conventions are source-agnostic (FR-006). |
| Liskov / Interface Segregation | ✅ | `WorkflowBuilder` unchanged. Counter injected as a narrow interface alongside `ProbeHistogram`. |
| Dependency Inversion | ✅ | Reconciler depends on `prometheus.ObserverVec` / a counter interface, not globals. |
| Self-Documenting Code | ✅ | Reason table and constants named for intent; no explanatory comments expected. |

**Post-design re-check**: still passing. One cross-feature change, not a violation: `resolveRunSource` must return an empty revision for fetch-failed runs (R5), tightening 004's rule that a pod node implies placed content. 004's contract G3 already requires this; the change makes it hold for input-artifact sources.

## Project Structure

### Documentation (this feature)

```text
specs/005-fetch-failure-classification/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── run-status.md
│   ├── fetch-reporting.md
│   ├── metrics.md
│   └── api-runs.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
operator/
├── api/v1alpha1/
│   ├── synthetictestrun_types.go        # + FetchFailure, FetchFailureReason, Status.FetchFailure, PhaseSourceFetchFailed
│   └── zz_generated.deepcopy.go         # regenerated
├── config/crd/bases/                    # regenerated CRD YAML
├── pkg/builder/source_revision.go       # + SourceFetchTemplate, SourceFetchReasonParameter, SourceFetchMessageParameter
├── internal/monitoring/metrics.go       # + synthetic_source_fetch_failures_total, LabelSourceType, LabelReason
├── internal/controller/
│   ├── fetch_failure.go                 # new: classifyFetchFailure, reasonFromMessage, sanitiseFetchMessage
│   ├── fetch_failure_test.go            # new
│   ├── testdata/argo-messages.yaml      # new: captured Argo messages and expected reasons
│   ├── run_source.go                    # empty revision when fetch failed
│   └── synthetictestrun_controller.go   # set phase/fetchFailure, skip probe, count fetch failure
└── cmd/main.go                          # inject fetch-failure counter

api/internal/httpapi/
├── store.go                             # + FetchFailureReason, FetchFailureMessage on SyntheticTestRunView
└── k8s_store.go                         # projectRun maps status.fetchFailure

charts/downlink/crds/                    # synced CRD
decisions/0011-synthetictest-source-union.md  # obligation 3: reason set + reporting shapes
packages/docs/src/content/docs/guides/fetch-failures.md  # new: phase, reasons, metric, alerting
CONTEXT.md                               # + Fetch Failure, Fetch Failure Reason
```

**Structure Decision**: Existing Go workspace layout. No new modules. No Grafana dashboard or UI changes.

## Complexity Tracking

No constitution violations. One deliberate addition beyond the minimum: channel 3 (message-based classification of input-artifact failures, R1/R3). It exists because #18 and #19 already plan to fetch via Argo input artifacts, where Argo's message is the only signal available without reading Pods.
