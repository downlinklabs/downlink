# Implementation Plan: Test Source Union on SyntheticTest

**Branch**: `003-test-source-union` | **Date**: 2026-12-10 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/specs/003-test-source-union/spec.md`

## Summary

Turn `SyntheticTest.spec.source` into a union with exactly one of `inline`, `git`, `bucket` or `oci`, enforced at admission by CEL rules on the CRD.

- `inline` keeps its current string type, so existing resources stay compatible with no conversion.
- `git`, `bucket` and `oci` are added as schema-only types that hold credentials as ServiceAccount names or Secret references only.
- The reconciler gets a `SourceSupported` status condition. Until the fetchers in #18–#20 ship, it refuses to schedule the non-inline types.
- A source contract ADR records what every source must do: place the tests, report a revision, and fail with a classified error.

## Technical Context

**Language/Version**: Go 1.26.1 (operator module)

**Primary Dependencies**: controller-runtime v0.21.0, controller-tools (controller-gen) v0.18.0, k8s.io/api and apimachinery v0.33.1, argo-workflows v3.7.14

**Storage**: Kubernetes API (CRD objects in etcd). No new storage.

**Testing**: Ginkgo/Gomega with envtest (Kubernetes 1.33 API server, which enforces CEL); plain Go unit tests for `SyntheticTestSource.Type()`

**Target Platform**: Kubernetes clusters with CRD CEL validation (GA since 1.29); validation ratcheting assumed (default since 1.30, GA 1.33)

**Project Type**: Kubernetes operator (CRD + controller) with a Helm chart

**Performance Goals**: CEL rules are presence checks only, so their cost is constant and well within the API server's per-CRD budget. Reconcile cost is unchanged for inline.

**Constraints**: Additive only (no field removed or retyped). Existing inline SyntheticTests must produce byte-identical CronWorkflow and ConfigMap output. No webhook.

**Scale/Scope**: About 4 new Go types, 1 status field, 1 reconciler branch, regenerated CRDs (operator and chart), 3 sample manifests, 1 ADR, and README/CONTEXT updates.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Assessment | Status |
|-----------|------------|--------|
| I. Kubernetes-Native | Source is declared in the CRD. The condition is written to status. CronWorkflow deletion happens only in the reconcile loop, and owner references are unchanged. | PASS |
| II. Workflow Delegation | `WorkflowBuilder` is unchanged. The supported-type decision sits in the reconciler through a pure helper, not in the builder. No Argo artifact fields appear in the API (FR-010). | PASS |
| III. Test-First | CEL cases, condition and CronWorkflow cases, and `Type()` unit tests are written to fail first in envtest. Tasks will order tests before implementation. | PASS (enforced in tasks) |
| IV. GitOps Compatibility | Every form is static YAML. Validation runs server-side, so Argo CD and Flux see the same errors. The `ref: main` default is written into the stored object; see the note below. Generated CRDs go to both `config/crd/bases` and `charts/downlink/crds`. | PASS |
| V. Observability | No change to metrics or reporter wiring. The status condition adds visibility. | PASS |
| Open/Closed | Union members are added as new fields, and `inline` keeps its type. Supported types are a single set that #18–#20 extend. | PASS |
| Single Responsibility | `Type()` classifies, the reconciler orchestrates, and the builder is untouched. | PASS |
| Self-Documenting Code | API field doc comments are required by controller-gen (they become CRD descriptions) and are allowed under the "user-facing schema" reading. There are no explanatory comments in logic. | PASS |
| Versioning | New CRD fields mean a MINOR bump. | PASS |

**GitOps default note**: API server defaulting adds `ref: main` to the stored object when it's omitted. Argo CD and Flux compare against live state using server-side or structured merge, which ignores fields the manifest doesn't set, so this does not show up as drift.

**Post-design re-check (after Phase 1)**: All gates still pass. The design adds no webhook, conversion or new project. Complexity Tracking is empty.

## Project Structure

### Documentation (this feature)

```text
specs/003-test-source-union/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── synthetictest-source-api.md
│   └── source-contract.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
operator/
├── api/v1alpha1/
│   ├── synthetictest_types.go            # union types, CEL markers, Conditions, Type()
│   ├── synthetictest_types_test.go       # NEW: Type() unit tests
│   └── zz_generated.deepcopy.go          # regenerated
├── config/
│   ├── crd/bases/downlinklabs.io_synthetictests.yaml   # regenerated
│   └── samples/
│       ├── synthetictest_git.yaml        # NEW
│       ├── synthetictest_bucket.yaml     # NEW
│       ├── synthetictest_oci.yaml        # NEW
│       └── kustomization.yaml            # list new samples
└── internal/controller/
    ├── synthetictest_controller.go       # SourceSupported gate, CronWorkflow cleanup, status patch
    ├── synthetictest_controller_test.go  # condition + CronWorkflow presence cases
    └── synthetictest_validation_test.go  # NEW: envtest admission cases (contract table)

charts/downlink/crds/downlinklabs.io_synthetictests.yaml  # regenerated
decisions/0011-synthetictest-source-union.md              # NEW ADR + normative source contract
decisions/0008-configmap-as-inline-test-source.md         # status note: source.s3 superseded by bucket
CONTEXT.md                                                # Git/Bucket/OCI Source glossary entries
README.md                                                 # source forms + credential order
```

**Structure Decision**: All of this lives in the existing `operator/` module, plus repo-level docs. `operator/pkg/builder` is not changed: its inline-empty guard stays as defence in depth, and the reconciler no longer reaches it for non-inline types. The `api/` service doesn't read `spec.source`, so it isn't changed.

## Implementation Approach

1. **Tests first (red)**:
   - envtest admission cases for every row of the contract's rejection table, plus acceptance of the four valid forms.
   - Reconciler cases: inline produces `SourceSupported=True` and a CronWorkflow. Git produces `False/UnsupportedSourceType` and no CronWorkflow. Switching inline to oci deletes the CronWorkflow.
   - `Type()` unit tests.
   - A regression test that an existing inline fixture yields the same CronWorkflow spec.
2. **API types**: Add `GitSource`, `BucketSource` and `OCISource` with markers from [data-model.md](./data-model.md). Add the union CEL rule on `SyntheticTestSource`, `MinLength=1` on `inline`, required `source`, `Conditions` on status, and `Type()`. Run `make manifests generate`.
3. **Reconciler**:
   - At the top of `Reconcile`, classify the source.
   - If it's unsupported: patch the condition, delete the owned CronWorkflow (ignore NotFound), and return.
   - Otherwise: patch `SourceSupported=True` and continue the existing path unchanged.
   - Add RBAC: `cronworkflows` already has `delete`, so nothing new is needed.
4. **Docs and samples**: ADR 0011 with the source contract, the ADR 0008 note, CONTEXT.md, README, three samples, and a release note about Helm not upgrading CRDs from `crds/`.
5. **Release**: MINOR version bump per the constitution.

## Risks

| Risk | Mitigation |
|------|------------|
| Existing objects with an empty or missing source fail validation on update | They never ran anyway (the builder rejected them). Ratcheting allows unrelated updates. Called out in the release notes. |
| Helm users don't get the new CRD on `helm upgrade` | Release note with an explicit `kubectl apply` step. With the old CRD, inline still works and the new fields are pruned. |
| Clients without strict field validation silently drop typo'd fields | Documented. kubectl and GitOps tools use strict validation by default (research R4). |
| Status patch conflicts with `SyntheticTestRunReconciler` writing `lastRunPhase` | Merge patch on `conditions` only. The other reconciler doesn't touch conditions. |

## Complexity Tracking

No constitution violations.
