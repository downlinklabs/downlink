---

description: "Task list for Record Resolved Source Revision on SyntheticTestRun (issue #16)"
---

# Tasks: Record Resolved Source Revision on SyntheticTestRun

**Input**: Design documents from `/specs/004-run-source-revision/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/run-status.md, contracts/api-runs.md, quickstart.md

**Tests**: REQUIRED. Constitution Principle III (Test-First, NON-NEGOTIABLE) applies. Run every test task and see it **fail** before starting its implementation task. Operator reconciler tests use the existing envtest suite (`operator/internal/controller/suite_test.go`). Pure functions get plain table tests.

**Organization**: Tasks are grouped by user story (US1–US3 from spec.md) in priority order.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies on incomplete tasks)
- **[Story]**: User story label (US1–US3)
- All paths are repo-relative. Run operator commands from `operator/` and API commands from `api/`.

## Conventions for every task

- Run `make test` from `operator/`. It already runs `manifests generate fmt vet`. Commit the regenerated files: `operator/api/v1alpha1/zz_generated.deepcopy.go`, `operator/config/crd/bases/downlinklabs.io_synthetictestruns.yaml`, and the chart copy under `charts/downlink/crds/`.
- Run `go test ./...` from `api/`.
- Write no explanatory comments in logic (constitution: Self-Documenting Code). Go doc comments on API struct fields are required, because controller-gen turns them into CRD field descriptions.
- Envtest objects need unique names per `It` block, because the suite shares one API server. Delete them in `AfterEach` or with `DeferCleanup`.
- Annotation keys, the parameter name and value formats are fixed by `specs/004-run-source-revision/data-model.md`. Use them verbatim.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Confirm the baseline is green before changing anything.

- [X] T001 Run `make test` and `make lint` in `operator/` and `go test ./...` in `api/` on the unmodified tree, and confirm all pass. Record any pre-existing failures in the PR description instead of fixing them here.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The status type and the shared source-revision helpers that every story needs. Behaviour is unchanged after this phase.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [X] T002 [P] Create `operator/pkg/builder/source_revision_test.go` (package `builder`, standard `testing`, table-driven) and confirm it fails to compile or fails:
  - `InlineRevision("")` returns `"sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"`.
  - `InlineRevision("abc")` returns `"sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"`.
  - `InlineRevision("a\n")` differs from `InlineRevision("a\r\n")` and from `InlineRevision("a")`, because no normalization is applied (spec edge case).
  - The result always matches `^sha256:[0-9a-f]{64}$`.
- [X] T003 Create `operator/pkg/builder/source_revision.go` to make T002 pass. Add exported constants `SourceTypeAnnotation = "downlinklabs.io/source-type"`, `SourceRevisionAnnotation = "downlinklabs.io/source-revision"` and `SourceRevisionParameter = "source-revision"`, and `func InlineRevision(inline string) string`, which returns `"sha256:" + lowercase hex(sha256.Sum256([]byte(inline)))`.
- [X] T004 [P] In `operator/api/v1alpha1/synthetictestrun_types.go`, add:
  ```go
  type RunSource struct {
      Type SourceType `json:"type"`
      Revision string `json:"revision,omitempty"`
  }
  ```
  Put `+kubebuilder:validation:Enum=inline;git;bucket;oci` and `+kubebuilder:validation:Required` on `Type`. Put `+kubebuilder:validation:Optional` and `+kubebuilder:validation:MaxLength=512` on `Revision`. Add `Source *RunSource json:"source,omitempty"` with `+kubebuilder:validation:Optional` to `SyntheticTestRunStatus`. Give each field a doc comment: `Type` is "the source type this run executed"; `Revision` is "the immutable revision of the test content this run executed; empty when the run ended before content was placed"; `Source` is "the source of the test content this run executed; absent on runs created before source tracking". Don't change any existing field (FR-010).
- [X] T005 Run `make manifests generate` in `operator/`. Confirm that `zz_generated.deepcopy.go` gains `RunSource` deep-copy functions and that both SyntheticTestRun CRD YAMLs (`operator/config/crd/bases/downlinklabs.io_synthetictestruns.yaml` and the copy in `charts/downlink/crds/`) gain `status.source` with the enum and `maxLength: 512`. If the chart copy isn't updated by the make target, copy it the same way spec 003 did. Then run `make test` and confirm the existing suite still passes.

**Checkpoint**: Types and helpers compile, generated files are committed, and existing tests are green.

---

## Phase 3: User Story 1 - See exactly what test code a run executed (Priority: P1) 🎯 MVP

**Goal**: Every SyntheticTestRun reconciled after upgrade has `status.source.type`. If its content was placed, it also has `status.source.revision`. For inline, the revision is `sha256:<hex>` of the inline string (FR-001, FR-002, FR-003, FR-005, FR-006).

**Independent Test**: Run an inline SyntheticTest and read the resulting SyntheticTestRun. `status.source.type` is `inline`, and `status.source.revision` equals `sha256:` plus the SHA-256 of `spec.source.inline` (quickstart §2).

### Tests for User Story 1 ⚠️ write first, confirm they fail

- [X] T006 [P] [US1] In `operator/internal/controller/workflow_builder_test.go`, add a `Describe("source annotations")` block. For an inline SyntheticTest (use `newSyntheticTest` and `sampleInline` from `synthetictest_fixtures_test.go`):
  - `BuildCronWorkflow` returns `Spec.WorkflowMetadata.Annotations` with `builder.SourceTypeAnnotation: "inline"` and `builder.SourceRevisionAnnotation: builder.InlineRevision(sampleInline)`.
  - `BuildWorkflow` returns the same two annotations on `ObjectMeta.Annotations`.
  - The existing `SyntheticTestLabel` labels are unchanged.
  - Two SyntheticTests with different inline strings get different revision annotations.
- [X] T007 [P] [US1] Create `operator/internal/controller/run_source_test.go` (Ginkgo `Describe("resolveRunSource")`, no envtest) with table entries over hand-built `*wfv1.Workflow` values:
  - (a) No `source-type` annotation → returns `nil`.
  - (b) Type `inline` and revision annotation set, with one node of `Type: wfv1.NodeTypePod` → `&RunSource{Type: "inline", Revision: <annotation>}`.
  - (c) Same as (b) with no Pod node (for example, only a `NodeTypeSteps` node or no nodes) → `Revision` is `""`, `Type` is still `inline` (FR-003).
  - (d) Type `git`, no revision annotation, and one Pod node whose `Outputs.Parameters` contains `{Name: "source-revision", Value: wfv1.AnyStringPtr("3f2a…40hex")}` → revision is the parameter value.
  - (e) Both a declared annotation and a reported parameter → the reported value wins.
  - (f) Reported parameter present but empty → falls back to the declared annotation when there is a Pod node.
  - (g) Two nodes both reporting `source-revision` → the result is deterministic (the node with the lexicographically smallest node ID wins).
- [X] T008 [P] [US1] In `operator/internal/controller/synthetictestrun_controller_test.go`, add a `Context("source revision")` in the envtest suite, reusing the existing Workflow-creation pattern (`makeCompletedWorkflow`). Add a helper `makeCompletedWorkflowWithSource(name, testName string, phase wfv1.WorkflowPhase, sourceType, revision string, withPodNode bool) *wfv1.Workflow`, which sets the two annotations and, when `withPodNode` is true, adds one `NodeTypePod` entry to `Status.Nodes`. Specs:
  - A Succeeded Workflow with a Pod node → the SyntheticTestRun has `Status.Source == &RunSource{Type: "inline", Revision: <rev>}`.
  - A Failed Workflow with a Pod node → the revision is still recorded (FR-002).
  - A Failed Workflow with no Pod node → `Type: "inline"` and empty `Revision` (FR-003).
  - A Workflow with no source annotations (pre-upgrade) → `Status.Source` is `nil` and reconcile succeeds (FR-008).
  - Reconciling the same Workflow twice → `Status.Source` is unchanged and no error occurs.

### Implementation for User Story 1

- [X] T009 [US1] In `operator/pkg/builder/workflow_builder.go`, add `func sourceAnnotations(test *downlinkv1alpha1.SyntheticTest) map[string]string`. It returns `{SourceTypeAnnotation: string(test.Spec.Source.Type())}` and, when the type is `inline`, adds `SourceRevisionAnnotation: InlineRevision(test.Spec.Source.Inline)`. Set it as `Annotations` on `CronWorkflowSpec.WorkflowMetadata` in `BuildCronWorkflow` and on the returned `Workflow.ObjectMeta` in `BuildWorkflow`. This makes T006 pass.
- [X] T010 [US1] Create `operator/internal/controller/run_source.go` with `func resolveRunSource(workflow *wfv1.Workflow) *downlinkv1alpha1.RunSource`, implementing the resolution rules in `specs/004-run-source-revision/data-model.md` ("Resolution rules"). Use `builder.SourceTypeAnnotation`, `builder.SourceRevisionAnnotation` and `builder.SourceRevisionParameter`. Iterate `workflow.Status.Nodes` in sorted node-ID order. Read a parameter value with `p.Value != nil && p.Value.String() != ""`. The function must be pure: no client and no logging. This makes T007 pass.
- [X] T011 [US1] In `operator/internal/controller/synthetictestrun_controller.go`, set `run.Status.Source = resolveRunSource(workflow)` next to the existing `Phase`, `Message`, `FinishedAt` and `ArtifactURL` assignments, before `r.Status().Update`. Don't change the probe metric code (FR-009). This makes T008 pass.
- [X] T012 [US1] Regenerate the inline golden file by running `UPDATE_GOLDEN=1 make test` in `operator/`. Review `operator/internal/controller/testdata/golden/inline_cronworkflow.yaml`. The only diff should be the two new `workflowMetadata.annotations` entries. Then run `make test` without `UPDATE_GOLDEN` and confirm it passes.

**Checkpoint**: US1 is complete and demonstrable. Inline runs record type and revision.

---

## Phase 4: User Story 2 - Answer "did the test change or did the site break?" (Priority: P1)

**Goal**: Equal revisions guarantee identical executed content, even when the SyntheticTest is edited between submission and pod start or while a run is in flight. Inline content is mounted from content-addressed, immutable ConfigMaps, so the declared revision and the mounted bytes match by construction (FR-004, SC-003; research R2, R3).

**Independent Test**: Two runs without an edit share a revision. After an edit, the next run has a different revision. A run in flight during an edit keeps the pre-edit revision, and its ConfigMap still exists (quickstart §3, §4).

### Tests for User Story 2 ⚠️ write first, confirm they fail

- [X] T013 [P] [US2] Extend `operator/pkg/builder/source_revision_test.go` with `InlineSourceConfigMapName` cases:
  - `InlineSourceConfigMapName("checkout", "abc")` returns `"checkout-source-ba7816bf8f"` (the first 10 hex characters of the SHA-256).
  - Different inline strings give different names.
  - A 250-character test name gives a result of at most 253 characters that still ends with `-source-<10 hex>`.
- [X] T014 [P] [US2] In `operator/internal/controller/workflow_builder_test.go`, extend the existing `"BuildCronWorkflow and BuildWorkflow share identical container and volume config"` block. The source volume's `ConfigMap.Name` equals `builder.InlineSourceConfigMapName(st.Name, st.Spec.Source.Inline)` for both builders. A Workflow built before an inline edit keeps its old ConfigMap name and old revision annotation, while one built after the edit gets the new ones (FR-004 at build time).
- [X] T015 [P] [US2] Create `operator/internal/controller/synthetictest_inline_source_test.go` (envtest). Each spec calls `(&SyntheticTestReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), WorkflowBuilder: &DefaultWorkflowBuilder{}}).Reconcile` directly, following `synthetictest_source_support_test.go`:
  - After the first reconcile, a ConfigMap named `InlineSourceConfigMapName(name, inline)` exists with `Immutable == true`, `Data["test.spec.ts"] == inline`, label `downlinklabs.io/synthetic-test: <name>`, annotation `downlinklabs.io/source-generation: "<metadata.generation>"`, and a controller owner reference to the SyntheticTest.
  - The CronWorkflow's source volume references that ConfigMap.
  - Reconciling twice without an edit creates no second ConfigMap and returns no error.
  - After an edit to `spec.source.inline`, a new ConfigMap exists, the CronWorkflow references the new one, and the previous one still exists.
  - After four successive edits (five generations), exactly three source ConfigMaps for the test remain: the current one and the two with the next-highest `source-generation`.
  - A pre-existing legacy ConfigMap `<name>-config`, owned by the SyntheticTest, is deleted after reconcile. A ConfigMap named `<name>-config` that the SyntheticTest doesn't own is left alone.
  - Source ConfigMaps of a different SyntheticTest in the same namespace are never deleted.
- [X] T016 [US2] Update the assertion at `operator/internal/controller/synthetictest_source_support_test.go:80`. It checks that `<name>-config` is absent for an unsupported source. Change it to check that no ConfigMap labelled `downlinklabs.io/synthetic-test=<name>` exists, so it keeps guarding "nothing is created for unsupported sources" after the rename. It should pass both before and after T019. This is a test refactor, not a new failing test.

### Implementation for User Story 2

- [X] T017 [US2] In `operator/pkg/builder/source_revision.go`, add `func InlineSourceConfigMapName(testName, inline string) string`. It returns `testName + "-source-" + hex[:10]` of the SHA-256 of `inline`, and truncates `testName` so the result is at most 253 characters. Add the exported constant `SourceGenerationAnnotation = "downlinklabs.io/source-generation"`. This makes T013 pass.
- [X] T018 [US2] In `operator/pkg/builder/workflow_builder.go` `buildWorkflowSpec`, replace `configMapName := test.Name + "-config"` with `InlineSourceConfigMapName(test.Name, test.Spec.Source.Inline)`. This makes T014 pass. The golden file now also changes the volume's ConfigMap name. Regenerate it as in T012 and review that this is the only extra diff.
- [X] T019 [US2] In `operator/internal/controller/synthetictest_controller.go`, replace the `CreateOrUpdate` of `<name>-config` (around lines 71–92) with a call to a new method `func (r *SyntheticTestReconciler) ensureInlineSourceConfigMap(ctx context.Context, st *downlinkv1alpha1.SyntheticTest) error`. It builds the ConfigMap described in T015 (`Immutable: ptr.To(true)`, data key `test.spec.ts`, label, `source-generation` annotation, controller reference) and calls `r.Create`, ignoring `AlreadyExists`. It must not update existing ConfigMaps, because they are immutable and the name implies the content.
- [X] T020 [US2] In `operator/internal/controller/synthetictest_controller.go`, add `func (r *SyntheticTestReconciler) pruneInlineSourceConfigMaps(ctx context.Context, st *downlinkv1alpha1.SyntheticTest) error`. Call it only **after** the CronWorkflow create/update has succeeded (around line 170+). It:
  - lists ConfigMaps in `st.Namespace` with label `downlinklabs.io/synthetic-test=<st.Name>`;
  - keeps only those controlled by `st` (`metav1.IsControlledBy`);
  - excludes the current name;
  - sorts the rest by the integer value of `source-generation` in descending order (unparseable values sort last);
  - keeps the first two and deletes the rest with `client.IgnoreNotFound`;
  - then deletes `<st.Name>-config` only if it exists and `metav1.IsControlledBy(cm, st)`.

  This makes T015 and T016 pass.
- [X] T021 [US2] Run `make test` in `operator/` and `go test ./...` in `api/`. The API trigger handler (`api/internal/httpapi/handlers_runs.go:113`) uses `BuildWorkflow` and now mounts the content-addressed name. Confirm `handlers_trigger_test.go` still passes. No API code change is expected (research R4).

**Checkpoint**: Revisions are trustworthy across edits. US1 and US2 together deliver the MVP of issue #16.

---

## Phase 5: User Story 3 - Retrieve the revision from the API server (Priority: P2)

**Goal**: `GET /api/v1/tests/{ns}/{name}/runs` and `GET /api/v1/runs/{ns}/{name}` return `sourceType` and `sourceRevision`, with `null` for pre-upgrade runs (FR-007, FR-008, SC-004, SC-005; `contracts/api-runs.md`).

**Independent Test**: Request a run from the API server. The two fields match the SyntheticTestRun status, and a run with no `status.source` returns `null` for both (quickstart §5).

### Tests for User Story 3 ⚠️ write first, confirm they fail

- [X] T022 [P] [US3] In `api/internal/httpapi/handlers_runs_test.go`, add `TestListRuns_SourceFieldsSerialized`. A `fakeStore` run with `SourceType: ptr("inline")` and `SourceRevision: ptr("sha256:abc")` serializes as `"sourceType":"inline"` and `"sourceRevision":"sha256:abc"`. Extend `TestListRuns_NullArtifactAndMessageSerializedCorrectly`, or add a sibling test, so that nil fields serialize as `"sourceType":null` and `"sourceRevision":null`.
- [X] T023 [P] [US3] Create `api/internal/httpapi/k8s_store_test.go` (package `httpapi`, internal test) with table tests of `(*k8sStore).projectRun`:
  - `Status.Source == nil` → both view fields are `nil`.
  - `Status.Source{Type: "inline", Revision: "sha256:…"}` → both set to those values, with the revision not truncated.
  - `Status.Source{Type: "git", Revision: ""}` → `SourceType` is `"git"` and `SourceRevision` is `nil`.

### Implementation for User Story 3

- [X] T024 [US3] In `api/internal/httpapi/store.go`, add `SourceType *string json:"sourceType"` and `SourceRevision *string json:"sourceRevision"` to `SyntheticTestRunView`, after `Message`. Use no `omitempty`: the fields are always present, matching `artifactUrl` and `message`.
- [X] T025 [US3] In `api/internal/httpapi/k8s_store.go` `projectRun`, map `r.Status.Source`. When it's non-nil, set `SourceType` to `string(Type)`, and set `SourceRevision` only when `Revision != ""`. This makes T022 and T023 pass.

**Checkpoint**: All three stories are complete.

---

## Phase 6: Polish & Cross-Cutting Concerns

- [X] T026 [P] Amend `decisions/0011-synthetictest-source-union.md`. Under "Source contract" → obligation 2, replace "#16 decides how the revision gets onto `SyntheticTestRun.status`" with the two reporting channels from `specs/004-run-source-revision/contracts/run-status.md` ("Reporting a revision"): the declared annotation `downlinklabs.io/source-revision` set by `WorkflowBuilder`, and the reported output parameter `source-revision`, which takes precedence. Add that a failed fetch must not emit the parameter, and that the run records `status.source.{type,revision}` (guarantees G1–G7).
- [X] T027 [P] Amend `decisions/0008-configmap-as-inline-test-source.md` with a dated "Amended 2026-12-14" note. Inline content is now rendered into immutable, content-addressed ConfigMaps `<test>-source-<h10>`. The current one and two previous ones (by `source-generation`) are retained, and the legacy `<test>-config` is removed. Give the reason: the declared revision must match the mounted bytes despite edit races and kubelet ConfigMap caching (research R2, R3).
- [X] T028 [P] In `CONTEXT.md`, under `### Execution` (after **SyntheticTestRun**), add the term **Source Revision**: "The immutable identifier of the exact test content a SyntheticTestRun executed, recorded at `status.source.revision` alongside `status.source.type`. Equal revisions mean identical test code. Content hash for inline, commit SHA for git, version/ETag or manifest hash for bucket, manifest digest for OCI." Add `_Avoid_: version, ref, test hash`.
- [X] T029 [P] In `README.md`, extend the "Test sources" section with "Which code did a run execute?". Show `kubectl get synthetictestrun <run> -o jsonpath='{.status.source}'` and the API `curl` from `specs/004-run-source-revision/quickstart.md` §5. Explain comparing the revisions of the last passing and first failing runs: if they're equal, the test didn't change. Note that runs from before the upgrade have no source information.
- [X] T030 Run `make lint` in `operator/` and `go vet ./...` in `api/`. Fix any findings in files touched by this feature.
- [X] T031 Run `specs/004-run-source-revision/quickstart.md` §2–§6 against a kind cluster with Argo Workflows, the operator (`make deploy`) and the API server from this branch. Record each step's result in `specs/004-run-source-revision/quickstart-results.md`, following `specs/003-test-source-union/quickstart-results.md`.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: No dependencies.
- **Foundational (Phase 2)**: Depends on Setup. Blocks all stories.
- **US1 (Phase 3)**: Depends on Foundational.
- **US2 (Phase 4)**: Depends on Foundational. T018 touches the same builder function as T009, so finish T009 first. The rest of US2 is independent of US1. Its tests still pass with or without the US1 annotations.
- **US3 (Phase 5)**: Depends only on Foundational (T004/T005, for the `RunSource` type). It can run in parallel with US1 and US2 because it lives in a different module (`api/`).
- **Polish (Phase 6)**: After all stories. T031 needs everything merged into the deployed images.

### Within Each Story

- Test tasks first, and confirm they fail (Principle III).
- Pure helpers, then builder, then reconciler.
- Regenerate the golden file (T012, T018) only after the builder change it reflects.

### Parallel Opportunities

- T002 ∥ T004 (different files).
- US1 tests T006 ∥ T007 ∥ T008.
- US2 tests T013 ∥ T014 ∥ T015.
- US3 tests T022 ∥ T023, and all of US3 ∥ US1/US2.
- Polish docs T026 ∥ T027 ∥ T028 ∥ T029.

## Parallel Example: User Story 1

```text
Task: "T006 [US1] builder source-annotation tests in operator/internal/controller/workflow_builder_test.go"
Task: "T007 [US1] resolveRunSource table tests in operator/internal/controller/run_source_test.go"
Task: "T008 [US1] envtest status.source specs in operator/internal/controller/synthetictestrun_controller_test.go"
```

## Parallel Example: User Story 3 alongside User Story 1

```text
Developer A: T006 → T009 → T012 (operator/)
Developer B: T022, T023 → T024 → T025 (api/)
```

---

## Implementation Strategy

### MVP First

1. Phase 1 → Phase 2.
2. Phase 3 (US1): stop and validate with quickstart §2. Inline runs now carry type and revision.
3. Phase 4 (US2): makes the revision trustworthy across edits. Ship US1 and US2 together. US1 alone has a narrow race where a run can mount content that was edited after submission.

### Incremental Delivery

1. US1 + US2 → the run record is complete and correct (the core of issue #16).
2. US3 → the API exposes it (acceptance criterion 2 of #16, scoped to the API).
3. Polish → ADRs, CONTEXT, README and the quickstart run.

### Notes

- No metric, Grafana or UI tasks, by design (spec FR-009 and Assumptions).
- Git, bucket and OCI fetchers (#18–#20) only need to emit the `source-revision` output parameter. No resolver changes are needed.
