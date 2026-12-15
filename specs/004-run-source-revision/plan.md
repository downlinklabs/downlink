# Implementation Plan: Record Resolved Source Revision on SyntheticTestRun

**Branch**: `004-run-source-revision` | **Date**: 2026-12-14 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/004-run-source-revision/spec.md`

## Summary

Each SyntheticTestRun records `status.source.{type,revision}` for the test content it executed. `WorkflowBuilder` stamps the source type and any statically known revision as Workflow annotations. A fetch step can report a revision at runtime through an Argo output parameter `source-revision`. One pure resolver in the run reconciler combines the two (research R1). For inline, the operator switches to content-addressed immutable ConfigMaps (`<test>-source-<h10>`), so the mounted bytes and the declared `sha256:` revision match by construction (R2). The API server projects the fields into run responses. Probe metrics are unchanged (R7). There is no UI or Grafana work; the CRD and API are the retrieval surfaces (R8).

## Technical Context

**Language/Version**: Go 1.26 (operator, API server)

**Primary Dependencies**: controller-runtime v0.21.0, argo-workflows/v3 v3.7.14 (types)

**Storage**: Kubernetes API (CRD status, ConfigMaps)

**Testing**: Ginkgo/Gomega with envtest (operator), `go test` (API server), golden file for the inline CronWorkflow

**Target Platform**: Kubernetes with Argo Workflows

**Project Type**: Kubernetes operator + HTTP API server (Go workspace: `operator/`, `api/`)

**Performance Goals**: Adds no extra API calls to the run reconcile path. Hashing is O(inline size, ≤ ~1 MB) per SyntheticTest reconcile.

**Constraints**: Additive CRD change only (v1alpha1, MINOR release). Probe metrics unchanged. `WorkflowBuilder` stays free of side effects.

**Scale/Scope**: Per test, three retained source ConfigMaps at most. Two Workflow annotations. One new status struct. Two new API fields.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Notes |
|-----------|--------|-------|
| I. Kubernetes-Native | ✅ | Revision lives in CR status. New ConfigMaps carry owner refs to the SyntheticTest. All writes happen in reconcile loops. |
| II. Workflow Delegation | ✅ | Annotation and ConfigMap-name mapping live in `WorkflowBuilder`. The reconciler only creates and prunes ConfigMaps and reads Workflow status. Fetchers report via Argo output parameters. |
| III. Test-First | ✅ | Tasks order failing tests first: resolver table tests, builder annotation/golden tests, envtest for status and ConfigMap GC, API projection test. |
| IV. GitOps Compatibility | ✅ | No new user-facing spec fields. Content-addressed ConfigMaps are operator-owned and invisible to GitOps diffs of the SyntheticTest. |
| V. Observability by Default | ✅ | No metric changes. The probe histogram and reporter-pushed metrics are untouched. |
| Single Responsibility | ✅ | Resolver is a pure function `resolveRunSource(*wfv1.Workflow) *RunSource`. ConfigMap naming is a pure function shared by builder and reconciler. |
| Open/Closed | ✅ | New source types report through the same output parameter without changing the reconciler (FR-006). The CRD change is additive. |
| Liskov / Interface Segregation | ✅ | `WorkflowBuilder` interface unchanged. The fake builder must emit the same annotations for the inputs it is given. |
| Dependency Inversion | ✅ | `SyntheticTestReconciler` keeps depending on the `WorkflowBuilder` interface; the resolver takes a Workflow value and has no dependencies. |
| Self-Documenting Code | ✅ | No explanatory comments expected. |

**Post-design re-check**: still passing. One compatibility note, not a violation: the inline golden CronWorkflow changes (annotations plus ConfigMap name). Spec 003's "identical CronWorkflow" guarantee covered the source-union change. ADR 0011 already states that the translation may change without an API change. The golden file is regenerated deliberately and ADR 0008 is amended.

## Project Structure

### Documentation (this feature)

```text
specs/004-run-source-revision/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── run-status.md
│   └── api-runs.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
operator/
├── api/v1alpha1/
│   ├── synthetictestrun_types.go       # + RunSource, Status.Source
│   └── zz_generated.deepcopy.go        # regenerated
├── config/crd/bases/                   # regenerated CRD YAML
├── pkg/builder/
│   ├── workflow_builder.go             # + source annotations, content-addressed ConfigMap name
│   └── source_revision.go              # new: InlineRevision, InlineSourceConfigMapName, annotation keys
├── internal/controller/
│   ├── synthetictest_controller.go     # create immutable source ConfigMap, prune old + legacy
│   ├── synthetictestrun_controller.go  # set status.source
│   ├── run_source.go                   # new: resolveRunSource (pure)
│   └── testdata/golden/inline_cronworkflow.yaml  # regenerated

api/internal/httpapi/
├── store.go                            # + SourceType, SourceRevision on SyntheticTestRunView
└── k8s_store.go                        # projectRun maps status.source

charts/downlink/crds/                   # synced CRD
decisions/0008-…, 0011-…                # amend: content-addressed ConfigMap; revision reporting channels
packages/docs/                          # where the revision appears; how to compare two runs
CONTEXT.md                              # + "Source Revision" term
```

**Structure Decision**: Existing Go workspace layout. No new modules. No UI or dashboard changes.

## Complexity Tracking

No constitution violations. One deliberate addition beyond the minimum: content-addressed ConfigMaps with pruning (R2, R3). It is the only way to guarantee FR-004 for inline sources against edit races and kubelet ConfigMap caching.
