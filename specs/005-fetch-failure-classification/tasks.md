---

description: "Task list for feature 005: classify fetch failures separately from test failures"
---

# Tasks: Classify Fetch Failures Separately from Test Failures

**Input**: Design documents from `specs/005-fetch-failure-classification/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Required. Constitution Principle III (Test-First, NON-NEGOTIABLE): every reconciler path gets a test that fails first.

**Organization**: Tasks are grouped by user story so each story can be implemented and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies on incomplete tasks)
- **[Story]**: User story label (US1–US4)
- All paths are repo-relative. Run operator commands from `operator/` and API commands from `api/`.

## Conventions for every task

- Run `make test` from `operator/`. It already runs `manifests generate fmt vet`. Commit the regenerated files: `operator/api/v1alpha1/zz_generated.deepcopy.go`, `operator/config/crd/bases/downlinklabs.io_synthetictestruns.yaml`, and the chart copy under `charts/downlink/crds/`.
- Run `go test ./...` from `api/`.
- Write no explanatory comments in logic (constitution: Self-Documenting Code). Go doc comments on API struct fields are required, because controller-gen turns them into CRD field descriptions.
- Envtest objects need unique names per `It` block, because the suite shares one API server. Delete them in `AfterEach` or with `DeferCleanup`.
- Names are fixed by `specs/005-fetch-failure-classification/data-model.md` and `contracts/`. Use them verbatim: phase `SourceFetchFailed`; reasons `Unauthorized`, `NotFound`, `Timeout`, `Unreachable`, `InvalidBundle`, `UnsupportedMediaType`, `Unknown`; template `fetch-source`; parameters `source-fetch-reason`, `source-fetch-message`; annotation `downlinklabs.io/fetch-failure-observed`; metric `synthetic_source_fetch_failures_total`.
- Classifier, reason table and sanitiser are pure functions: no client, no logging.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Confirm a clean baseline.

- [X] T001 Run `make test` and `make lint` in `operator/` and `go test ./...` in `api/` on the unmodified tree, and confirm all pass. Record any pre-existing failures in the PR description instead of fixing them here.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Types, constants and CRD schema that every story uses.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [X] T002 [P] In `operator/api/v1alpha1/synthetictestrun_types.go`, add:
  - `type FetchFailureReason string` with constants `FetchFailureUnauthorized = "Unauthorized"`, `FetchFailureNotFound = "NotFound"`, `FetchFailureTimeout = "Timeout"`, `FetchFailureUnreachable = "Unreachable"`, `FetchFailureInvalidBundle = "InvalidBundle"`, `FetchFailureUnsupportedMediaType = "UnsupportedMediaType"`, `FetchFailureUnknown = "Unknown"`, and `func (r FetchFailureReason) IsKnown() bool`.
  - `const PhaseSourceFetchFailed = "SourceFetchFailed"`.
  - `type FetchFailure struct` with `Reason FetchFailureReason json:"reason"` marked `+kubebuilder:validation:Required` and `+kubebuilder:validation:Enum=Unauthorized;NotFound;Timeout;Unreachable;InvalidBundle;UnsupportedMediaType;Unknown`, and `Message string json:"message,omitempty"` marked `+kubebuilder:validation:Optional` and `+kubebuilder:validation:MaxLength=1024`. Doc comments: reason is "why the run's test source could not be fetched"; message is "a short, secret-free description of the fetch failure".
  - On `SyntheticTestRunStatus`, after `Source`, the field `FetchFailure *FetchFailure json:"fetchFailure,omitempty"` marked `+kubebuilder:validation:Optional`, doc comment "FetchFailure explains why the test source could not be fetched. Present only when phase is SourceFetchFailed."
  - Update the `Phase` trailing comment to `// Succeeded, Failed, Error, Running, SourceFetchFailed`.
- [X] T003 [P] In `operator/pkg/builder/source_revision.go`, add exported constants `SourceFetchTemplate = "fetch-source"`, `TestRunTemplate = "run"`, `SourceFetchReasonParameter = "source-fetch-reason"` and `SourceFetchMessageParameter = "source-fetch-message"`. In `operator/pkg/builder/workflow_builder.go` (around line 147), replace the literal `Name: "run"` with `Name: TestRunTemplate`. The inline golden file must not change.
- [X] T004 Run `make test` in `operator/`. Confirm `zz_generated.deepcopy.go` gains `FetchFailure` deep-copy functions, both SyntheticTestRun CRD YAMLs (`operator/config/crd/bases/downlinklabs.io_synthetictestruns.yaml` and the copy in `charts/downlink/crds/`) gain `status.fetchFailure` with the seven-value enum and `maxLength: 1024`, and the existing suite still passes. Copy the CRD to the chart the same way spec 004 did if the make target does not.

**Checkpoint**: Types and constants exist; behaviour unchanged.

---

## Phase 3: User Story 1 - A fetch failure is not reported as a test failure (Priority: P1) 🎯 MVP

**Goal**: Runs whose fetch step failed end in `SourceFetchFailed`, are not observed in the probe histogram, have an empty revision, and update `lastRunPhase`. Covers classifier channels 1 and 2 (research R1).

**Independent Test**: Reconcile a completed Workflow with a failed `fetch-source` node and confirm the SyntheticTestRun phase is `SourceFetchFailed`, `fetchFailure` is set, the revision is empty, no probe histogram sample was added, and `SyntheticTest.status.lastRunPhase` is `SourceFetchFailed`. Quickstart §2–§4.

### Tests for User Story 1 ⚠️ write first, confirm they fail

- [X] T005 [P] [US1] Create `operator/internal/controller/fetch_failure_test.go` (Ginkgo `Describe("classifyFetchFailure")`, no envtest) with table entries over hand-built `*wfv1.Workflow` values. Build nodes with `TemplateName`, `Phase`, `Message` and `Outputs.Parameters` (use `wfv1.AnyStringPtr`):
  - succeeded workflow, no fetch nodes → `nil`;
  - failed workflow whose only failed node is `TestRunTemplate` with message `Error (exit code 1)` → `nil` (test failure);
  - failed `fetch-source` node with output parameter `source-fetch-reason=Unauthorized` and `source-fetch-message=token rejected` → `{Unauthorized, "token rejected"}`;
  - any node (not necessarily `fetch-source`) reporting `source-fetch-reason=NotFound` → `{NotFound, …}` (channel 1 wins regardless of template);
  - reported reason `Bogus` → reason `Unknown`;
  - failed `fetch-source` node, no parameters, message `exit code 1` → `{Unknown, "exit code 1"}`;
  - `fetch-source` node in phase `Error` → treated like `Failed`;
  - `fetch-source` node `Succeeded` and `run` node `Failed` with `Error (exit code 1)` → `nil` (F2: content placed, test failed);
  - reported reason on a node AND failed `fetch-source` node with a different message → reported reason and message win (precedence);
  - two nodes reporting reasons → the one with the lowest node ID wins (iterate `Status.Nodes` in sorted ID order, like `fetchReportedRevision`).
- [X] T006 [P] [US1] In `operator/internal/controller/run_source_test.go`, add entries to the `resolveRunSource` table: a workflow annotated `source-type=git` and `source-revision=<sha>` with a pod node, a failed `fetch-source` node and no reported revision → `RunSource{Type: git, Revision: ""}` (research R5, contract F6). An identical workflow with no failed fetch node still returns the declared revision (004 behaviour unchanged).
- [X] T007 [P] [US1] In `operator/internal/controller/synthetictestrun_controller_test.go`, add `Describe("SyntheticTestRun fetch failures")` (envtest). Add a helper `makeFetchFailedWorkflow(name, testName, sourceType, reason string) *wfv1.Workflow` built on `makeCompletedWorkflow` with phase `wfv1.WorkflowFailed`, annotation `builderpkg.SourceTypeAnnotation`, a `FinishedAt`, and one `fetch-source` node in phase `Failed` that reports `reason` via `source-fetch-reason` when `reason != ""`. Use `newTestRegistry` and a test fetch-failure counter (see T012; until then construct the reconciler without it and expect the spec to fail to compile, which counts as failing). Specs:
  - run `status.phase == "SourceFetchFailed"`, `status.fetchFailure.reason == "Unauthorized"`, `status.source.type == "oci"`, `status.source.revision == ""`;
  - `sampleCount(reg, "synthetic_test_duration_seconds") == 0` after reconcile (FR-008);
  - the parent SyntheticTest's `status.lastRunPhase == "SourceFetchFailed"` (FR-007);
  - a `makeCompletedWorkflow(..., wfv1.WorkflowFailed, …)` with no fetch nodes still yields phase `Failed`, `fetchFailure == nil`, and one probe sample with `status="failed"` (regression guard, FR-002);
  - reconciling the same fetch-failed Workflow twice leaves phase and `fetchFailure` unchanged.

### Implementation for User Story 1

- [X] T008 [US1] Create `operator/internal/controller/fetch_failure.go` with `func classifyFetchFailure(workflow *wfv1.Workflow) *downlinkv1alpha1.FetchFailure` implementing channels 1 and 2 from `specs/005-fetch-failure-classification/contracts/fetch-reporting.md` ("Precedence"): sorted node IDs; channel 1 reads `builder.SourceFetchReasonParameter` / `builder.SourceFetchMessageParameter`, mapping unknown values to `FetchFailureUnknown` via `IsKnown`; channel 2 matches nodes with `TemplateName == builder.SourceFetchTemplate` and phase `wfv1.NodeFailed` or `wfv1.NodeError`, reason `FetchFailureUnknown`, message from `node.Message`. Leave a single call site where US2 will plug in channel 3 and message-based inference. This makes T005 pass.
- [X] T009 [US1] In `operator/internal/controller/run_source.go`, change `resolveRunSource` so that when `classifyFetchFailure(workflow) != nil` the returned `Revision` is `""`. Keep the function pure. This makes T006 pass.
- [X] T010 [US1] In `operator/internal/controller/synthetictestrun_controller.go` `Reconcile`, call `classifyFetchFailure` once after the run is fetched or created. When non-nil: set `run.Status.Phase = downlinkv1alpha1.PhaseSourceFetchFailed`, `run.Status.FetchFailure` to the result, `run.Status.Message` to the result's message; skip `observeProbeMetric` entirely. When nil: keep today's behaviour exactly and set `run.Status.FetchFailure = nil`. `lastRunPhase` already copies `run.Status.Phase`; confirm it now carries `SourceFetchFailed`. This makes T007 pass except the counter assertions added in US3.

**Checkpoint**: A failed fetch step no longer looks like a test failure. US1 is shippable on its own (reason `Unknown` or reported).

---

## Phase 4: User Story 2 - Know why the fetch failed (Priority: P1)

**Goal**: Every fetch-failed run carries a correct reason and a secret-free message, including input-artifact failures on the test pod (channel 3), and the API server returns them.

**Independent Test**: Feed captured Argo messages through the classifier and confirm each maps to its expected reason with a sanitised message; request a fetch-failed run from the API and confirm `fetchFailureReason` and `fetchFailureMessage`. Quickstart §5 and §7.

### Tests for User Story 2 ⚠️ write first, confirm they fail

- [X] T011 [P] [US2] Create seed fixtures in `operator/internal/controller/testdata/argo-messages.yaml`: a `messages` list of `{name, reason, message}` entries, with `name` as `<provider>-<case>`, `message` as a `|-` literal block, and `reason` set to `none` for messages that must not classify. Seed with representative Argo v3.7 texts for: `s3-missing-key` (NoSuchKey → `NotFound`), `s3-bad-credentials` (SignatureDoesNotMatch / AccessDenied → `Unauthorized`), `s3-endpoint-down` (`dial tcp: lookup nonexistent.invalid: no such host` → `Unreachable`), `s3-io-timeout` (`i/o timeout` → `Timeout`), `s3-corrupt-archive` (`gzip: invalid header` → `InvalidBundle`), `oci-media-type` (`unsupported media type` → `UnsupportedMediaType`), `test-failure-exit-code` (`Error (exit code 1)` → `none`), and `pod-deadline` (Argo's "Pod was active on the node longer than the specified deadline" → `none`, research R3 known limit). Set `provisional: true` at the top of the file; T029 replaces seeds with captured text.
- [X] T012 [P] [US2] In `operator/internal/controller/fetch_failure_test.go`, add:
  - `Describe("reasonFromMessage")`: iterate every entry in `testdata/argo-messages.yaml` and assert the `(reason, ok)` pair; plus inline table cases for each row in `specs/005-fetch-failure-classification/research.md` R3, case-insensitivity, and table order (a message containing both `403` and `timeout` resolves to the earlier row, `Timeout`).
  - `Describe("sanitiseFetchMessage")`: `https://user:tok@host/repo.git` → `https://host/repo.git`; `https://bucket.s3.amazonaws.com/key?X-Amz-Signature=abc&X-Amz-Credential=def` → `https://bucket.s3.amazonaws.com/key`; `token=abc password=xyz region=eu` → `token=[REDACTED] password=[REDACTED] region=eu`; runs of whitespace and newlines collapse to one space; a 5000-byte message becomes at most 1024 bytes, ends with `…`, and is valid UTF-8 when the cut lands inside a multi-byte rune; empty stays empty.
  - New `classifyFetchFailure` table entries for channel 3: a `TestRunTemplate` node `Failed` whose message is the `s3-missing-key` fixture → `{NotFound, sanitised message}`; same node with `test-failure-exit-code` → `nil`; a failed `fetch-source` node without a reported reason whose message is the `s3-endpoint-down` fixture → `Unreachable` (inference also applies to channel 2); every returned message is passed through `sanitiseFetchMessage` (assert on a message containing a presigned URL).
- [X] T013 [P] [US2] In `operator/internal/controller/synthetictestrun_controller_test.go` `Describe("SyntheticTestRun fetch failures")`, add a spec: a Workflow annotated `source-type=bucket` with a `TestRunTemplate` pod node `Failed` carrying the `s3-missing-key` fixture text plus a presigned URL → run phase `SourceFetchFailed`, `fetchFailure.reason == "NotFound"`, `status.message == status.fetchFailure.message`, neither contains `X-Amz-Signature`, and `len(message) <= 1024`.
- [X] T014 [P] [US2] In `api/internal/httpapi/k8s_store_test.go`, extend the `projectRun` table: a run with `Status.FetchFailure{Reason: NotFound, Message: "m"}` → `FetchFailureReason == ptr("NotFound")`, `FetchFailureMessage == ptr("m")`; a run with `FetchFailure == nil` (including a pre-upgrade run with no `Source`) → both `nil` (A2).
- [X] T015 [P] [US2] In `api/internal/httpapi/handlers_runs_test.go`, add `TestListRuns_FetchFailureFieldsSerialized` (non-nil fields serialize as `"fetchFailureReason":"NotFound"`, `"fetchFailureMessage":"m"`; nil fields as `null`) and `TestGetRun_FetchFailureFieldsSerialized`. In `api/internal/httpapi/handlers_trigger_test.go`, add a test that a `fakeStore` whose latest run has phase `SourceFetchFailed` lets the trigger proceed (no 409, contract A3). This last test is expected to pass already; keep it as a guard.

### Implementation for User Story 2

- [X] T016 [US2] In `operator/internal/controller/fetch_failure.go`, add `func reasonFromMessage(message string) (downlinkv1alpha1.FetchFailureReason, bool)` as an ordered slice of `{reason, substrings}` rows exactly as in research R3 (lower-cased `strings.Contains`), and an `artifactLoadMarkers` slice used only by channel 3 (seed: `failed to load artifact`, `artifact`; refine in T029). Add channel 3 to `classifyFetchFailure`: a `TestRunTemplate` node in `NodeFailed`/`NodeError` whose message contains an artifact-load marker and for which `reasonFromMessage` returns `ok`. For channel 2 with no reported reason, use `reasonFromMessage` and fall back to `Unknown`. This makes the reason/classifier parts of T012 pass.
- [X] T017 [US2] In `operator/internal/controller/fetch_failure.go`, add `func sanitiseFetchMessage(message string) string` per research R7 (URL userinfo removed, query and fragment removed, `key=value` redacted when the key contains `token`, `secret`, `password`, `signature` or `credential` case-insensitively, whitespace collapsed, truncated to at most 1024 bytes on a rune boundary ending with `…`). Apply it to every message `classifyFetchFailure` returns. This makes the rest of T012 and T013 pass.
- [X] T018 [US2] In `api/internal/httpapi/store.go`, add `FetchFailureReason *string json:"fetchFailureReason"` and `FetchFailureMessage *string json:"fetchFailureMessage"` to `SyntheticTestRunView`, after `SourceRevision`, with no `omitempty`. In `api/internal/httpapi/k8s_store.go` `projectRun`, map `r.Status.FetchFailure`: when non-nil set the reason, and set the message only when non-empty. This makes T014 and T015 pass.

**Checkpoint**: Fetch-failed runs are self-explaining in status and through the API.

---

## Phase 5: User Story 3 - Monitor fetch failures as an infrastructure signal (Priority: P2)

**Goal**: `synthetic_source_fetch_failures_total{test_name,test_suite,environment,source_type,reason}` increments exactly once per fetch-failed run.

**Independent Test**: Reconcile several fetch-failed Workflows and confirm the counter equals the number of runs per `(source_type, reason)`, while `synthetic_test_duration_seconds` is unchanged. Quickstart §6.

### Tests for User Story 3 ⚠️ write first, confirm they fail

- [X] T019 [P] [US3] In `operator/internal/controller/synthetictestrun_controller_test.go`, add `newTestFetchFailureCounter(reg *prometheus.Registry) *prometheus.CounterVec` registering a counter with the name and labels from `specs/005-fetch-failure-classification/contracts/metrics.md`. Pass it as `FetchFailureCounter` in every reconciler built in `Describe("SyntheticTestRun fetch failures")`. Specs:
  - after one `oci`/`Unauthorized` fetch failure for a test labelled `downlinklabs.io/environment=prod` and `downlinklabs.io/test-suite=checkout`, the counter has value 1 for `{test_name, test_suite="checkout", environment="prod", source_type="oci", reason="Unauthorized"}`;
  - unlabelled tests use `unknown` for `test_suite` and `environment`, matching the probe histogram;
  - reconciling the same Workflow twice keeps the value at 1, and the run has annotation `downlinklabs.io/fetch-failure-observed=true`;
  - a `Failed` test-failure run and a `Succeeded` run leave the counter at 0.
- [X] T020 [P] [US3] Create `operator/internal/monitoring/metrics_test.go` (standard `testing`) asserting `NewFetchFailureCounter()` returns a collector registered on `ctrlmetrics.Registry` with name `synthetic_source_fetch_failures_total`, help `Synthetic test runs that ended because their test source could not be fetched`, and labels exactly `test_name`, `test_suite`, `environment`, `source_type`, `reason`.

### Implementation for User Story 3

- [X] T021 [US3] In `operator/internal/monitoring/metrics.go`, add `LabelSourceType = "source_type"`, `LabelReason = "reason"`, `FetchFailureLabelNames = []string{LabelTestName, LabelTestSuite, LabelEnvironment, LabelSourceType, LabelReason}`, a package-level `fetchFailureCounter` (`prometheus.NewCounterVec`, name and help from T020) registered in `init()`, and `func NewFetchFailureCounter() *prometheus.CounterVec`. This makes T020 pass.
- [X] T022 [US3] In `operator/internal/controller/synthetictestrun_controller.go`, add the field `FetchFailureCounter interface{ With(prometheus.Labels) prometheus.Counter }` to `SyntheticTestRunReconciler`. Add `observeFetchFailure(ctx, run, testName, testSuite, environment string) error`, guarded by annotation `downlinklabs.io/fetch-failure-observed` exactly like `observeProbeMetric`, incrementing with `source_type` from `run.Status.Source.Type` (empty string if nil) and `reason` from `run.Status.FetchFailure.Reason`. Call it in place of `observeProbeMetric` when the run is fetch-failed. This makes T019 pass.
- [X] T023 [US3] In `operator/cmd/main.go` (around line 222), pass `FetchFailureCounter: monitoring.NewFetchFailureCounter()` to `SyntheticTestRunReconciler`. Run `make test` and confirm the full suite passes, including earlier specs that construct the reconciler without the counter (they never hit a fetch failure).

**Checkpoint**: A storage outage is one spike on one metric.

---

## Phase 6: User Story 4 - Know what to alert on (Priority: P3)

**Goal**: Readers find the phase, reasons, metric and recommended default alerting in the docs, and fetcher authors find the reporting contract in ADR 0011.

**Independent Test**: Follow the docs page to configure the two example alerts, cause a fetch failure (quickstart §2), and confirm only the fetch-failure alert would fire.

- [X] T024 [P] [US4] Create `packages/docs/src/content/docs/guides/fetch-failures.md` (Starlight frontmatter `title: Fetch failures`, `description:`). Sections: what `SourceFetchFailed` means and how it differs from `Failed`; a table of the seven reasons with typical causes from `specs/005-fetch-failure-classification/data-model.md`; reading it with `kubectl get synthetictestrun <run> -o jsonpath='{.status.fetchFailure}'` and through the API (`fetchFailureReason`, `fetchFailureMessage`); the metric from `contracts/metrics.md`; "Recommended alerting" with the two example rules from `contracts/metrics.md` and the default: page Developers on test failures, ticket the storage/credential owner on fetch failures; a warning that tools treating any non-`Succeeded` phase as a test failure undo this separation. Check `packages/docs/astro.config.mjs` and add the page to the sidebar if it is not auto-generated.
- [X] T025 [P] [US4] Amend `decisions/0011-synthetictest-source-union.md`, "Source contract" obligation 3: replace "which #17 defines" with the seven-reason set, the two shapes and precedence from `specs/005-fetch-failure-classification/contracts/fetch-reporting.md` (dedicated `fetch-source` step reporting `source-fetch-reason` / `source-fetch-message`; input artifact on the `run` template classified from Argo's message with captured fixtures required per fetcher), that a fetch-failed run ends in `SourceFetchFailed` with an empty revision, and that inline never produces it.
- [X] T026 [P] [US4] In `CONTEXT.md`, under `### Execution` after **Source Revision**, add **Fetch Failure**: "A SyntheticTestRun that ended because its test source could not be fetched. Phase `SourceFetchFailed`, with a reason and a secret-free message in `status.fetchFailure`. Never counted as a test failure; counted on `synthetic_source_fetch_failures_total`." `_Avoid_: fetch error, source error, infra failure`. Add **Fetch Failure Reason**: "One of `Unauthorized`, `NotFound`, `Timeout`, `Unreachable`, `InvalidBundle`, `UnsupportedMediaType`, `Unknown`." In the **Source Contract** entry, keep "classified fetch error" and link nothing else.

**Checkpoint**: The separation is documented and the contract is in the ADR.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [X] T027 [P] In `README.md`, in the "Test sources" section, add a short "When the source can't be fetched" paragraph linking to the docs page from T024 and naming the `SourceFetchFailed` phase.
- [X] T028 Run `make lint` in `operator/` and `go vet ./...` in `api/`. Fix any findings in files touched by this feature.
- [X] T029 Run `specs/005-fetch-failure-classification/quickstart.md` §2–§8 against a kind cluster with Argo Workflows v3.7, MinIO, and the operator (`make deploy`) and API server from this branch. In §5, replace each seed `message` in `operator/internal/controller/testdata/argo-messages.yaml` with the captured text, remove `provisional: true`, adjust `artifactLoadMarkers` and the reason rows in `fetch_failure.go` if the real text differs, and re-run `make test`. Record each step's result, including whether Argo kept output parameters on the failed step (research R2), in `specs/005-fetch-failure-classification/quickstart-results.md`, following `specs/004-run-source-revision/quickstart-results.md`.
- [X] T030 Add to the PR description a release-notes line: "SyntheticTestRun gains a fourth terminal phase, `SourceFetchFailed`. Consumers that switch on phase should handle it explicitly rather than treating it as a test failure." Note the MINOR version bump (additive CRD change).

- [ ] T031 After the classifier fix from the T029 lab run is built and deployed to the lab, re-run `specs/005-fetch-failure-classification/quickstart.md` §5 and §6, and update the §5 and §6 rows in `specs/005-fetch-failure-classification/quickstart-results.md`. Expected: missing key, bad credentials, endpoint down and the `./` archive end in `SourceFetchFailed` with `NotFound`, `Unauthorized`, `Unreachable` and `InvalidBundle`, are counted on `synthetic_source_fetch_failures_total`, and add nothing to `synthetic_test_duration_seconds`.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: No dependencies.
- **Foundational (Phase 2)**: Depends on Setup. Blocks all stories.
- **US1 (Phase 3)**: Depends on Foundational.
- **US2 (Phase 4)**: Operator tasks (T011–T013, T016–T017) depend on US1's `fetch_failure.go` (T008). API tasks (T014, T015, T018) depend only on Foundational and can run in parallel with US1.
- **US3 (Phase 5)**: Depends on US1 (T010, the fetch-failed branch in the reconciler). Independent of US2.
- **US4 (Phase 6)**: Docs only; can start after Foundational, but finalise wording after US2 and US3 land.
- **Polish (Phase 7)**: After all stories. T029 needs everything deployed.

### Within Each Story

- Test tasks first, and confirm they fail (Principle III).
- Pure helpers (`fetch_failure.go`), then `run_source.go`, then the reconciler, then wiring.
- T010 and T022 edit the same function; do them in order.

### Parallel Opportunities

- T002 ∥ T003.
- US1 tests T005 ∥ T006 ∥ T007.
- US2 tests T011 ∥ T012 ∥ T013 ∥ T014 ∥ T015, and the whole API track (T014 → T015 → T018) ∥ US1.
- US3 tests T019 ∥ T020.
- US4 T024 ∥ T025 ∥ T026, and ∥ any code story.

## Parallel Example: User Story 1

```text
Task: "T005 [US1] classifyFetchFailure table tests in operator/internal/controller/fetch_failure_test.go"
Task: "T006 [US1] resolveRunSource empty-revision entries in operator/internal/controller/run_source_test.go"
Task: "T007 [US1] envtest fetch-failure specs in operator/internal/controller/synthetictestrun_controller_test.go"
```

## Parallel Example: API track alongside User Story 1

```text
Developer A: T005–T007 → T008 → T009 → T010 (operator/)
Developer B: T014, T015 → T018 (api/)
Developer C: T024, T025, T026 (docs)
```

---

## Implementation Strategy

### MVP First

1. Phase 1 → Phase 2.
2. Phase 3 (US1): stop and validate with quickstart §2–§4. A failed fetch step now ends in `SourceFetchFailed`, is kept off the probe histogram and has no revision. This alone stops a storage outage from paging Developers.
3. Phase 4 (US2): ship with US1 if possible; without it, input-artifact failures (git/bucket) still look like test failures.

### Incremental Delivery

1. US1 + US2 → correct, explained run records (acceptance criteria 1 and 2 of #17).
2. US3 → the metric (criterion 3).
3. US4 → alerting guidance and ADR (criterion 4).
4. Polish → captured fixtures replace seeds, quickstart results recorded.

### Notes

- Inline runs never produce `SourceFetchFailed` (research R8); all fetch failures in tests and the quickstart come from hand-built Workflows.
- Fetchers #18–#20 need no reconciler changes: they follow `contracts/fetch-reporting.md` and, for input artifacts, add captured fixtures and table rows.
- No Grafana dashboard or UI tasks, by design.
