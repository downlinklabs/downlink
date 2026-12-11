---

description: "Task list for Test Source Union on SyntheticTest (issue #15)"
---

# Tasks: Test Source Union on SyntheticTest

**Input**: Design documents from `/specs/003-test-source-union/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/synthetictest-source-api.md, contracts/source-contract.md, quickstart.md

**Tests**: REQUIRED. Constitution Principle III (Test-First, NON-NEGOTIABLE) applies. Every test task must be run and seen to **fail** before its implementation task starts. Admission and reconciler tests use the existing envtest suite (`operator/internal/controller/suite_test.go`), which loads CRDs from `operator/config/crd/bases`. Its API server enforces CEL, so a marker change only takes effect after `make manifests`.

**Organization**: Tasks are grouped by user story (US1–US6 from spec.md) in priority order.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies on incomplete tasks)
- **[Story]**: User story label (US1–US6)
- All paths are repo-relative. Run Go commands from `operator/`.

## Conventions for every task

- Run `make test` from `operator/`. It already runs `manifests generate fmt vet` first (`operator/Makefile:112`), so regenerated CRDs and deepcopy files are always fresh. Commit the regenerated files: `operator/api/v1alpha1/zz_generated.deepcopy.go`, `operator/config/crd/bases/downlinklabs.io_synthetictests.yaml` and `charts/downlink/crds/downlinklabs.io_synthetictests.yaml`.
- Write no explanatory comments in logic (constitution: Self-Documenting Code). Go doc comments on API struct fields are required, because controller-gen turns them into CRD field descriptions.
- Envtest objects need unique names per `It` block, because the suite shares one API server. Delete them in `AfterEach`.
- Expect admission failures with `apierrors.IsInvalid(err)` and assert on the message substrings given in `specs/003-test-source-union/contracts/synthetictest-source-api.md` ("Rejections at admission" table).

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Confirm the baseline is green before changing anything.

- [X] T001 Run `make test` and `make lint` in `operator/` on the unmodified tree and confirm both pass. Record any pre-existing failures in the PR description instead of fixing them here.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Add the Go types every story's tests need in order to compile. These are **type shapes only**: no new validation markers, no CEL, no reconciler changes. After this phase, behaviour is unchanged.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [X] T002 In `operator/api/v1alpha1/synthetictest_types.go`, add `GitSource{URL string json:"url"; Ref string json:"ref,omitempty"; Path string json:"path,omitempty"; SecretRef *corev1.LocalObjectReference json:"secretRef,omitempty"}`, `BucketSource{Provider string json:"provider"; URL string json:"url"; ServiceAccountName string json:"serviceAccountName,omitempty"; SecretRef *corev1.LocalObjectReference json:"secretRef,omitempty"}` and `OCISource{Ref string json:"ref"; PullSecrets []corev1.LocalObjectReference json:"pullSecrets,omitempty"}`. Give each field a one-line doc comment describing it for CRD users. Use the existing `v1` import alias for `k8s.io/api/core/v1`.
- [X] T003 In `operator/api/v1alpha1/synthetictest_types.go`, extend `SyntheticTestSource` with `Git *GitSource json:"git,omitempty"`, `Bucket *BucketSource json:"bucket,omitempty"` and `OCI *OCISource json:"oci,omitempty"`. Leave `Inline string json:"inline,omitempty"` **exactly as it is**: same type and same JSON tag (research R1).
- [X] T004 In `operator/api/v1alpha1/synthetictest_types.go`, add `Conditions []metav1.Condition` to `SyntheticTestStatus` with JSON tag `json:"conditions,omitempty"` and markers `+listType=map`, `+listMapKey=type` and `+kubebuilder:validation:Optional`.
- [X] T005 Run `make manifests generate` in `operator/`. Confirm `zz_generated.deepcopy.go` and both CRD YAMLs (`operator/config/crd/bases/downlinklabs.io_synthetictests.yaml`, `charts/downlink/crds/downlinklabs.io_synthetictests.yaml`) gain the new fields. Then run `make test` and confirm the existing suite still passes.
- [X] T006 Create `operator/internal/controller/synthetictest_fixtures_test.go` (package `controller`) with a helper `newSyntheticTest(name string, source downlinkv1alpha1.SyntheticTestSource) *downlinkv1alpha1.SyntheticTest`. It returns an object in namespace `default` with `Schedule: "*/5 * * * *"`, `Entrypoint: "run"` and the given source. Also add `const sampleInline = "import { test } from '@playwright/test'; test('noop', () => {});"`.

**Checkpoint**: The types compile, generated files are committed, and the existing tests are green. User stories can start.

---

## Phase 3: User Story 1 - Existing inline tests keep working (Priority: P1) 🎯 MVP

**Goal**: SyntheticTests with a non-empty `spec.source.inline` string validate, are stored unchanged, and reconcile to the same ConfigMap and CronWorkflow as before (FR-003, SC-001).

**Independent Test**: Apply `operator/config/samples/cache_v1alpha1_synthetictest.yaml` to a cluster with the new CRD and operator. It is accepted, `kubectl diff` is empty, and the CronWorkflow spec is identical to the pre-upgrade output (quickstart §2).

### Tests for User Story 1 ⚠️ (write first, see them fail)

- [X] T007 [P] [US1] Create `operator/internal/controller/synthetictest_compat_test.go` with Ginkgo specs:
  - (a) Creating `newSyntheticTest("compat-inline", SyntheticTestSource{Inline: sampleInline})` succeeds, and reading it back gives `Spec.Source.Inline == sampleInline` with `Git`, `Bucket` and `OCI` all nil.
  - (b) Creating a SyntheticTest with `Source: SyntheticTestSource{}` (inline empty) fails with `apierrors.IsInvalid`.
  - (c) An unstructured create (`unstructured.Unstructured`, `apiVersion: downlinklabs.io/v1alpha1`, `kind: SyntheticTest`) whose `spec` has no `source` key fails with `apierrors.IsInvalid`, and the error message contains `spec.source`.

  Specs (b) and (c) must FAIL before T009 and T010.
- [X] T008 [P] [US1] In `operator/internal/controller/workflow_builder_test.go`, add a regression spec. Build a CronWorkflow from a SyntheticTest with `Source: SyntheticTestSource{Inline: sampleInline}` and assert that `cw.Spec.WorkflowSpec` deep-equals (`Equal`) a golden value captured from the current `DefaultWorkflowBuilder` output. Capture it by running the builder on the unmodified code path once and pasting the resulting struct literal, or store YAML in `operator/internal/controller/testdata/golden/inline_cronworkflow.yaml` and compare after `sigsyaml.Unmarshal`. This spec passes now and must keep passing; it guards SC-001.

### Implementation for User Story 1

- [X] T009 [US1] In `operator/api/v1alpha1/synthetictest_types.go`, add `+kubebuilder:validation:MinLength=1` to `SyntheticTestSource.Inline` (data-model: "**Unchanged type.** New: MinLength=1."). Do not change its type or JSON tag.
- [X] T010 [US1] In `operator/api/v1alpha1/synthetictest_types.go`, make `SyntheticTestSpec.Source` required: add `+kubebuilder:validation:Required` and change the JSON tag to `json:"source"` (data-model: "Becomes **required**"). Run `make manifests` and confirm `source` appears under `spec.required` in both CRD YAMLs.
- [X] T011 [US1] Run `make test`. T007 (a–c) and T008 must pass, along with every existing spec in `operator/internal/controller/` (they all set a non-empty inline source).

**Checkpoint**: Inline behaviour is preserved and guarded by tests. This is deliverable on its own.

---

## Phase 4: User Story 2 - Declare where test code lives (Priority: P1)

**Goal**: Each of the four source forms in the contract's "Accepted forms" section is accepted and round-trips intact, and git `ref` defaults to `main` (FR-004, FR-005, FR-006).

**Independent Test**: Create one SyntheticTest per source type in envtest and read each back with its fields intact (quickstart §1).

### Tests for User Story 2 ⚠️

- [X] T012 [P] [US2] Create `operator/internal/controller/synthetictest_sources_test.go` with one spec per accepted form from `specs/003-test-source-union/contracts/synthetictest-source-api.md`:
  - git with url, ref, path and secretRef
  - git with only `url: https://github.com/acme/synthetics.git`; assert the stored `Ref == "main"` and `Path == ""`
  - bucket `provider: s3`, `url: s3://acme-synthetics/checkout/`, `serviceAccountName: synthetics-reader`
  - bucket `provider: gcs` with `secretRef.name: synthetics-gcs`
  - bucket `provider: azure` with url only
  - oci `ref: ghcr.io/acme/checkout-tests:v1.4.2` with `pullSecrets: [{name: ghcr-pull}]`

  Each must create successfully and read back with every field equal. The default-ref spec must FAIL before T013.

### Implementation for User Story 2

- [X] T013 [US2] In `operator/api/v1alpha1/synthetictest_types.go`, add the validation markers from data-model.md:
  - `GitSource.URL`: `+kubebuilder:validation:Required`, `+kubebuilder:validation:MinLength=1` ("MinLength=1. Accepts https and SSH forms." Do **not** add a pattern.)
  - `GitSource.Ref`: `+kubebuilder:default=main` (default "`main`")
  - `GitSource.Path`: `+kubebuilder:validation:Optional` (default `""`, the repository root)
  - `BucketSource.URL`: `+kubebuilder:validation:Required`, `+kubebuilder:validation:MinLength=1`
  - `OCISource.Ref`: `+kubebuilder:validation:Required`, `+kubebuilder:validation:MinLength=1`
  - `OCISource.PullSecrets`: `+listType=atomic`, `+kubebuilder:validation:Optional`
- [X] T014 [US2] Run `make test` in `operator/`. T012 (`operator/internal/controller/synthetictest_sources_test.go`) must pass, and T007 and T008 must still pass.

**Checkpoint**: All four forms can be declared.

---

## Phase 5: User Story 3 - Invalid source declarations are rejected at apply time (Priority: P1)

**Goal**: Zero or multiple source types, missing required fields, bad providers and unknown fields are rejected at admission with messages that name the problem (FR-001, FR-002, FR-008, FR-009, SC-002, SC-003).

**Independent Test**: Apply each rejected manifest from the contract's "Rejections at admission" table and confirm the listed message (quickstart §3).

### Tests for User Story 3 ⚠️

- [X] T015 [P] [US3] Create `operator/internal/controller/synthetictest_validation_test.go` with a Ginkgo `DescribeTable` holding one entry per row of the contract's "Rejections at admission" table, **excluding** the bucket-credentials row (US4) and the unknown-field row (T016). Each entry builds the SyntheticTest, calls `k8sClient.Create`, and asserts `apierrors.IsInvalid(err)` and `ContainSubstring(<message from table>)`. Rows:
  - `source: {}` → `exactly one of inline, git, bucket, oci must be set`
  - inline and git both set → same message
  - git and oci both set → same message
  - `git: {}` (URL empty) → `spec.source.git.url`
  - `bucket.provider: minio` → `spec.source.bucket.provider: Unsupported value`
  - `oci: {}` → `spec.source.oci.ref`

  Add one positive spec: an existing valid inline SyntheticTest updated to `Source{Git: &GitSource{URL: "https://example.com/r.git"}}` (inline cleared) is accepted (US3 scenario 5, FR-012). The two-member and empty-source rows must FAIL before T017.
- [X] T016 [P] [US3] In `operator/internal/controller/synthetictest_validation_test.go`, add a spec that creates an `unstructured.Unstructured` SyntheticTest with `spec.source.git: {url: "https://example.com/r.git", refs: "main"}`, using `client.WithFieldValidation(metav1.FieldValidationStrict)` (or `&client.CreateOptions{Raw: &metav1.CreateOptions{FieldValidation: "Strict"}}`). Assert the error message contains `unknown field "spec.source.git.refs"` (research R4). This should pass once T013 lands, because structural schemas reject unknown fields under strict validation. It guards against anyone adding `x-kubernetes-preserve-unknown-fields`.

### Implementation for User Story 3

- [X] T017 [US3] In `operator/api/v1alpha1/synthetictest_types.go`, add this marker on the `SyntheticTestSource` type:
  `// +kubebuilder:validation:XValidation:rule="[has(self.inline), has(self.git), has(self.bucket), has(self.oci)].exists_one(x, x)",message="exactly one of inline, git, bucket, oci must be set"`
- [X] T018 [US3] In `operator/api/v1alpha1/synthetictest_types.go`, add `+kubebuilder:validation:Required` and `+kubebuilder:validation:Enum=s3;gcs;azure` to `BucketSource.Provider` (data-model: "Enum: `s3`, `gcs`, `azure`").
- [X] T019 [US3] Run `make test`. T015 and T016 must pass, and every earlier test must stay green. Check the generated `x-kubernetes-validations` block in `operator/config/crd/bases/downlinklabs.io_synthetictests.yaml` under `spec.source`.

**Checkpoint**: The union is enforced at admission.

---

## Phase 6: User Story 4 - Credentials stay out of the resource (Priority: P2)

**Goal**: No source field accepts a secret value. Bucket credentials are either a ServiceAccount name or a Secret reference, never both (FR-007).

**Independent Test**: Inspect the generated CRD schema and run the credential specs (US4 acceptance scenarios 1–3).

### Tests for User Story 4 ⚠️

- [X] T020 [P] [US4] Create `operator/internal/controller/synthetictest_credentials_test.go` with these specs:
  - (a) Bucket with both `ServiceAccountName: "reader"` and `SecretRef: &LocalObjectReference{Name: "s"}` fails with `IsInvalid` and the message `set at most one of serviceAccountName, secretRef`.
  - (b) Bucket with only `ServiceAccountName` is accepted.
  - (c) Git with `SecretRef{Name: "git-creds"}` is accepted and reads back with only `Name` set.
- [X] T021 [P] [US4] Create `operator/api/v1alpha1/synthetictest_schema_test.go` (package `v1alpha1_test`, plain `testing`). It loads `../../config/crd/bases/downlinklabs.io_synthetictests.yaml`, walks `spec.versions[0].schema.openAPIV3Schema.properties.spec.properties.source`, and fails if any property name (case-insensitive) under `git`, `bucket` or `oci` matches `password|token|key|secret` **except** `secretRef` and `pullSecrets`, or if `secretRef` or any `pullSecrets` item has any property other than `name`. This guards SC-004 against future additions.

### Implementation for User Story 4

- [X] T022 [US4] In `operator/api/v1alpha1/synthetictest_types.go`, add this marker on the `BucketSource` type:
  `// +kubebuilder:validation:XValidation:rule="!(has(self.serviceAccountName) && has(self.secretRef))",message="set at most one of serviceAccountName, secretRef"`
  (data-model: BucketSource CEL rule).
- [X] T023 [US4] Run `make test` in `operator/`. T020 (`operator/internal/controller/synthetictest_credentials_test.go`) and T021 (`operator/api/v1alpha1/synthetictest_schema_test.go`) must pass, along with all earlier tests.

**Checkpoint**: The credential rules are enforced and guarded by tests.

---

## Phase 7: User Story 5 - Source types that are declared but not yet runnable fail loudly (Priority: P2)

**Goal**: For `git`, `bucket` and `oci`, the reconciler sets `SourceSupported=False/UnsupportedSourceType`, deletes any CronWorkflow it owns, and doesn't schedule the test. For `inline` it sets `SourceSupported=True/Supported` and keeps the existing behaviour (FR-011, FR-012, SC-005).

**Independent Test**: Reconcile a git-source SyntheticTest and confirm the condition is False and there is no CronWorkflow. Edit it to inline, reconcile again, and confirm the condition is True and a CronWorkflow exists (quickstart §4, §5).

### Tests for User Story 5 ⚠️

- [X] T024 [P] [US5] Create `operator/api/v1alpha1/synthetictest_source_type_test.go` (package `v1alpha1`, plain `testing`, table-driven) for `SyntheticTestSource.Type()`:
  - `{Inline:"x"}` → `SourceTypeInline`
  - `{Git:&GitSource{}}` → `SourceTypeGit`
  - `{Bucket:&BucketSource{}}` → `SourceTypeBucket`
  - `{OCI:&OCISource{}}` → `SourceTypeOCI`
  - `{}` → `""`

  This fails to compile before T026.
- [X] T025 [P] [US5] In `operator/internal/controller/synthetictest_controller_test.go`, add a `Context("source support")` with specs that call `(&SyntheticTestReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), WorkflowBuilder: &DefaultWorkflowBuilder{}}).Reconcile` directly:
  - (a) For an inline test: after reconcile, `meta.FindStatusCondition(st.Status.Conditions, "SourceSupported")` has `Status=True`, `Reason="Supported"`, and the `wfv1.CronWorkflow` with the test's name exists.
  - (b) For `Git{URL:"https://example.com/r.git"}`: the condition has `Status=False` and `Reason="UnsupportedSourceType"`, the message contains `git`, `k8sClient.Get` of the CronWorkflow returns NotFound, and no ConfigMap `<name>-config` exists.
  - (c) Create inline and reconcile (CronWorkflow exists), then update the source to `OCI{Ref:"ghcr.io/a/b:v1"}` (clear inline) and reconcile. The CronWorkflow is NotFound and the condition is False with a message containing `oci`.
  - (d) Starting from (b), update the source to inline and reconcile. The condition becomes True and the CronWorkflow exists.

  Specs (a)–(d) must FAIL before T027–T029.

### Implementation for User Story 5

- [X] T026 [US5] In `operator/api/v1alpha1/synthetictest_types.go`, add `type SourceType string` with constants `SourceTypeInline = "inline"`, `SourceTypeGit = "git"`, `SourceTypeBucket = "bucket"` and `SourceTypeOCI = "oci"`. Add a value-receiver method `func (s SyntheticTestSource) Type() SourceType` that returns the first set member in the order inline, git, bucket, oci, or `""` when none is set. It must be pure. Also add the exported constants `ConditionSourceSupported = "SourceSupported"`, `ReasonSupported = "Supported"` and `ReasonUnsupportedSourceType = "UnsupportedSourceType"`. Run `make generate` so controller-gen does not try to deepcopy the new string type (add `+kubebuilder:object:generate=false` only if controller-gen complains).
- [X] T027 [US5] In `operator/internal/controller/synthetictest_controller.go`, add a package-level `var supportedSourceTypes = map[downlinkv1alpha1.SourceType]bool{downlinkv1alpha1.SourceTypeInline: true}`. This is the single extension point #18–#20 will widen (research R6, Open/Closed).
- [X] T028 [US5] In `operator/internal/controller/synthetictest_controller.go`, add `func (r *SyntheticTestReconciler) reconcileSourceSupport(ctx context.Context, st *downlinkv1alpha1.SyntheticTest) (supported bool, err error)`. It:
  1. Computes `t := st.Spec.Source.Type()`.
  2. Builds a `metav1.Condition{Type: ConditionSourceSupported, ObservedGeneration: st.Generation}`. When `supportedSourceTypes[t]`, use `Status: True`, `Reason: ReasonSupported` and `Message: "source type " + t + " is supported"`. Otherwise use `Status: False`, `Reason: ReasonUnsupportedSourceType` and `Message: fmt.Sprintf("source type %q is not supported by this operator version", t)`.
  3. Takes `patch := client.MergeFrom(st.DeepCopy())`, calls `meta.SetStatusCondition(&st.Status.Conditions, cond)`, then `r.Status().Patch(ctx, st, patch)`.
  4. When unsupported, deletes `&wfv1.CronWorkflow{ObjectMeta: {Name: st.Name, Namespace: st.Namespace}}` with `client.IgnoreNotFound`.
  5. Returns `supported`.
- [X] T029 [US5] In `operator/internal/controller/synthetictest_controller.go`, call `reconcileSourceSupport` in `Reconcile` immediately after the SyntheticTest `Get` and before the ConfigMap block. On error, return it. When `supported` is false, return `ctrl.Result{}, nil` without running the ConfigMap, ServiceAccount, Role, RoleBinding, CronWorkflow or artifact-repository steps. Leave the inline path below it byte-for-byte unchanged. RBAC already grants `delete` on `cronworkflows` and `patch` on `synthetictests/status` (lines 47 and 53), so no marker change is needed.
- [X] T030 [US5] Run `make test` in `operator/`. T024 (`operator/api/v1alpha1/synthetictest_source_type_test.go`) and T025 (`operator/internal/controller/synthetictest_controller_test.go`) must pass, T008's golden CronWorkflow must still be identical, and `SyntheticTestRunReconciler` specs (which write `lastRunPhase`) must still pass, confirming the status patches don't conflict.

**Checkpoint**: Accepted-but-inert resources are visible and never scheduled.

---

## Phase 8: User Story 6 - Source contract is documented (Priority: P3)

**Goal**: A single document states what every source must do: place the tests, report a revision, and finish with a classified outcome, plus the credential order (FR-013, FR-014, SC-006).

**Independent Test**: A reviewer reading only `decisions/0011-synthetictest-source-union.md` can state the three obligations and the credential order (quickstart §6).

### Implementation for User Story 6

- [X] T031 [P] [US6] Create `decisions/0011-synthetictest-source-union.md` following the format of `decisions/0008-configmap-as-inline-test-source.md` (`# 11. SyntheticTest source union`, `Date: 2026-12-10`, `## Status` Accepted, `## Context`, `## Decision`, `## Consequences`). In Decision, state:
  - the union and the "exactly one" rule
  - that `inline` stays a string (why: no breaking retype)
  - no configMap source type
  - Argo artifact fields are not exposed
  - credential order: workload identity via ServiceAccount, then `secretRef`
  - the `SourceSupported` condition gating unsupported types

  Add a `## Source contract` section with the normative text copied verbatim from `specs/003-test-source-union/contracts/source-contract.md` (Obligations, the revision table, Non-obligations, Credentials). Link to issues #14–#20.
- [X] T032 [P] [US6] In `decisions/0008-configmap-as-inline-test-source.md`, change `## Status` to `Accepted. Amended by [0011](0011-synthetictest-source-union.md): the reserved source.s3 is superseded by source.bucket with provider: s3.` Don't edit the rest of the ADR.
- [X] T033 [P] [US6] In `CONTEXT.md`, under `### Source models`:
  - Update **Inline Source** to say it is one member of the source union and the only type the operator can currently run.
  - Replace the **S3 Source _(planned)_** entry with three entries: **Git Source** _(schema only)_, **Bucket Source** _(schema only)_ and **OCI Source** _(schema only)_. Each gets a one-sentence definition from `specs/003-test-source-union/data-model.md` and an `_Avoid_:` line.
  - Add a **Source Contract** entry pointing to ADR 0011.
- [X] T034 [P] [US6] Create `operator/config/samples/synthetictest_git.yaml`, `operator/config/samples/synthetictest_bucket.yaml` and `operator/config/samples/synthetictest_oci.yaml`, copying the git, bucket (workload-identity variant) and oci forms from `specs/003-test-source-union/contracts/synthetictest-source-api.md`. Use the same `metadata` shape as `cache_v1alpha1_synthetictest.yaml` (namespace `downlink`), with names `git-synthetic`, `bucket-synthetic` and `oci-synthetic`, `schedule: "*/5 * * * *"` and `entrypoint: run`. Add all three to `resources:` in `operator/config/samples/kustomization.yaml`.
- [X] T035 [US6] In `README.md`, add a "Test sources" section. It shows the four forms (link to the samples from T034), states that only `inline` runs in this release and that the others report `SourceSupported=False` until their fetchers ship, gives the credential order (ServiceAccount/workload identity first, `secretRef` fallback, never secret values in the CR), and links to ADR 0011.

**Checkpoint**: The contract is published, and the child issues can build against it.

---

## Phase 9: Polish & Cross-Cutting Concerns

- [X] T036 Create `operator/internal/controller/synthetictest_samples_test.go`. It reads each file `operator/config/samples/synthetictest_{git,bucket,oci}.yaml` and `cache_v1alpha1_synthetictest.yaml`, decodes it into `downlinkv1alpha1.SyntheticTest`, sets the namespace to `default`, gives it a unique name, and asserts `k8sClient.Create` succeeds. This keeps the samples valid against the CRD.
- [X] T037 Add release notes to the PR description:
  - a MINOR version change
  - an upgrade step: Helm does not upgrade CRDs from `charts/downlink/crds`, so run `kubectl apply -f charts/downlink/crds/downlinklabs.io_synthetictests.yaml` before `helm upgrade` (research R8)
  - SyntheticTests with an empty or missing `source` are now rejected; they never ran before
  - `git`, `bucket` and `oci` are schema-only in this release
- [X] T038 Run `make lint` and `make test` in `operator/`. Fix any lint findings in the files touched by this feature.
- [ ] T039 Run the cluster scenarios in `specs/003-test-source-union/quickstart.md` §2–§5 against a kind cluster with Argo Workflows (`make install`, `make run`). Record the results (pass/fail per section) in the PR description.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: none
- **Foundational (Phase 2)**: depends on Setup. **Blocks every story**, because the tests need the new types to compile.
- **US1 (Phase 3)**: depends on Foundational
- **US2 (Phase 4)**: depends on Foundational
- **US3 (Phase 5)**: depends on Foundational. Its update-to-git positive spec also needs T013 (git `url` markers) to be meaningful, so run it after US2.
- **US4 (Phase 6)**: depends on Foundational
- **US5 (Phase 7)**: depends on Foundational. Spec T025(c) relies on the union rule only indirectly (it clears inline when switching), so there is no hard dependency on US3.
- **US6 (Phase 8)**: no code dependency. It can be done any time after Foundational, and is best done after US5 so the README reflects the final behaviour.
- **Polish (Phase 9)**: depends on all stories. T036 needs T034.

### Shared-file ordering

All marker tasks edit `operator/api/v1alpha1/synthetictest_types.go`: T009, T010, T013, T017, T018, T022 and T026. They must run **sequentially**, in ID order. Their test tasks live in separate files and can be written in parallel ahead of time.

### Within Each User Story

- Write the test task, run `make test`, and see the targeted spec fail (red).
- Do the implementation tasks, then `make test` (green).
- Commit per story. Generated files are committed together with the marker change.

### Parallel Opportunities

- After Phase 2, all test-writing tasks are in different files and can be written together: T007, T008, T012, T015, T016 (same file as T015, so write them in one sitting), T020, T021, T024 and T025.
- The US6 docs tasks T031–T034 are all different files and can run fully in parallel, alongside any code phase.

---

## Parallel Example: after Foundational

```text
Task: "T007 [US1] compat specs in operator/internal/controller/synthetictest_compat_test.go"
Task: "T012 [US2] accepted-forms specs in operator/internal/controller/synthetictest_sources_test.go"
Task: "T015 [US3] rejection table in operator/internal/controller/synthetictest_validation_test.go"
Task: "T020 [US4] credential specs in operator/internal/controller/synthetictest_credentials_test.go"
Task: "T024 [US5] Type() unit tests in operator/api/v1alpha1/synthetictest_source_type_test.go"
Task: "T031 [US6] ADR 0011 in decisions/0011-synthetictest-source-union.md"
```

---

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Phase 1 → Phase 2 → Phase 3 (US1).
2. **Stop and validate**: existing inline tests are unchanged (T008 golden, quickstart §2). Shipping this alone is safe, because it only tightens validation on inputs that never ran.

### Incremental Delivery

1. US1: compatibility guarded
2. US2 and US3: union declared and enforced (closes issue acceptance criterion 1)
3. US4: credential rules
4. US5: unsupported types visible and inert
5. US6: contract documented (closes issue acceptance criterion 3)
6. Polish: samples tested, release notes, cluster validation

### Issue #15 acceptance criteria mapping

| Criterion | Tasks |
|-----------|-------|
| CRD schema with CEL validation enforcing exactly one source type | T002–T005, T013, T015–T019 |
| Existing inline tests keep working unchanged | T007–T011, T030 |
| Contract documented | T031, T033, T035 |

---

## Notes

- [P] means a different file with no dependency on incomplete tasks.
- Do not change `operator/pkg/builder/workflow_builder.go`. Its inline-empty guard stays as defence in depth (plan: Structure Decision).
- Do not add a webhook, a conversion, or `x-kubernetes-preserve-unknown-fields`.
- Commit after each story checkpoint.
