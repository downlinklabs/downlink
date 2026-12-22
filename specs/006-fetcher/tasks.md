---

description: "Task list for feature 006: fetcher"
---

# Tasks: Fetcher

**Input**: Design documents from `specs/006-fetcher/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Required. Constitution Principle III (Test-First, NON-NEGOTIABLE): write each test task first and see it fail before writing the implementation task that follows it.

**Organization**: Tasks are grouped by user story (US1–US7 from spec.md) so each story can be implemented and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies on incomplete tasks)
- **[Story]**: User story label (US1–US7)
- All paths are repo-relative. Run operator commands from `operator/`, fetcher commands from `fetcher/`, and API commands from `api/`.

## Conventions for every task

- Work on branch `006-fetcher`, created from `main`.
- Run `make test` from `operator/`; it already runs `manifests generate fmt vet`. Commit the regenerated files: `operator/api/v1alpha1/zz_generated.deepcopy.go`, `operator/config/crd/bases/downlinklabs.io_synthetictests.yaml`, and the chart copy in `charts/downlink/crds/downlinklabs.io_synthetictests.yaml`.
- Run `go test ./...` and `go vet ./...` from `api/`.
- Run `make test` and `make lint` from `fetcher/` (envtest, using the CRDs in `../operator/config/crd/bases`).
- `fetcher/` is its own Go module in the workspace. It may import `github.com/downlinklabs/downlink/operator/api/v1alpha1` and `.../operator/pkg/...`, never `.../operator/internal/...`.
- Write no explanatory comments in logic (constitution: Self-Documenting Code). Go doc comments on API struct fields are required, because controller-gen turns them into CRD descriptions.
- Envtest objects need unique names per `It` block, because the suite shares one API server. Clean up with `DeferCleanup`.
- Use these names verbatim (data-model.md and contracts/):
  - status: `status.source` (`observedGeneration`, `revision`, `sourceHash`, `digest`, `url`, `history[]`, `lastError{reason,message,time}`); condition `SourceReady` with reasons `Pending`, `Ready`, `Unauthorized`, `NotFound`, `Unreachable`, `Timeout`, `Unknown`;
  - functions: `ExternalSourceHash`, `Schedulable`; builder error `ErrSourceNotReady`; API error code `source_not_ready`;
  - binary and image: `downlink-fetcher`;
  - flags: `--fetcher-enabled` (operator); `--poll-interval`, `--pull-timeout`, `--data-dir`, `--public-url`, `--signing-key-file`, `--bind-address`, `--metrics-bind-address` (fetcher);
  - metrics: `downlink_fetcher_checks_total`, `downlink_fetcher_pulls_total`, `downlink_fetcher_revision_age_seconds`, `downlink_fetcher_download_requests_total`, `downlink_fetcher_store_bytes`.
- The fetcher writes **only** `status.source`, through one helper (data-model S5). It never writes conditions.
- Validation runs on the lab cluster `the-grid` with a `sha-<short>` dev build. kind is only for `make test-e2e`.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Clean baseline, branch, and empty skeletons for the new binary.

- [X] T001 Create branch `006-fetcher` from `main`. Run `make test` and `make lint` in `operator/` and `go test ./...` in `api/` on the unmodified tree, and confirm all pass. Record any pre-existing failures in the PR description instead of fixing them here.
- [X] T002 Create the Go module `fetcher/`, following the `api/` module:
  - `fetcher/go.mod` with `module github.com/downlinklabs/downlink/fetcher`, `go 1.26.1`, and requires matching `api/go.mod`'s versions of controller-runtime, client-go, apimachinery and argo-workflows, plus `golang.org/x/sync` and `github.com/prometheus/client_golang`;
  - add `./fetcher` to `go.work`, and run `go work sync`;
  - `fetcher/.golangci.yml`, copied from `operator/.golangci.yml`;
  - `fetcher/Makefile` with targets `test` (installs envtest assets like `operator/Makefile`, and sets `KUBEBUILDER_ASSETS`), `lint`, `fmt`, `vet` and `docker-build`.
- [X] T003 [P] Create package directories with a `doc.go` (package clause only) in each: `fetcher/internal/fetcher/`, `fetcher/internal/git/`, `operator/pkg/redact/`.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: API types, the shared hash and schedulable functions, redaction, the gating flag, the fetcher binary with its image and chart, and e2e infrastructure. Every story depends on these.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

### Tests first

- [X] T004 [P] Write table tests in `operator/api/v1alpha1/synthetictest_source_status_test.go` for `ExternalSourceHash(SyntheticTestSource) string`:
  - The result has the form `sha256:<64 hex>`.
  - The same git block gives the same hash.
  - Changing any of `url`, `ref`, `path` or `secretRef.name` changes the hash.
  - Field order in JSON does not affect it (the hash is computed from the Go struct through canonical `encoding/json`).
  - An inline source returns `""`.
- [X] T005 [P] Write table tests in the same file for `Schedulable(test *SyntheticTest) bool`. It is true only when `SourceSupported` is `True`, `status.source.revision != ""`, and `status.source.sourceHash == ExternalSourceHash(spec.source)` (data-model "Schedulable rule"). Cover: no `status.source`; revision set but the hash is stale; revision and hash match but `SourceSupported=False`; inline (always false, because inline does not use this path).
- [X] T006 [P] Move the sanitiser tests from `operator/internal/controller/fetch_failure_test.go` (the cases covering `sanitiseFetchMessage` and `stripURLSecrets`) into `operator/pkg/redact/redact_test.go`, against exported `redact.Message(string) string` and `redact.URL(string) string`. Add a case: `http://downlink-fetcher.downlink.svc:8080/v1/artifacts/a/b/abc.tar.gz?token=Qm9` becomes `http://downlink-fetcher.downlink.svc:8080/v1/artifacts/a/b/abc.tar.gz` (no query string).

### Implementation

- [X] T007 Add types to `operator/api/v1alpha1/synthetictest_source_status.go`: `SourceStatus{ObservedGeneration int64; Revision, SourceHash, Digest, URL string; History []SourceRevision; LastError *SourceError}`, `SourceRevision{Revision, Digest, SourceHash, URL string; PreparedTime metav1.Time}` and `SourceError{Reason FetchFailureReason; Message string; Time metav1.Time}`. Use `+kubebuilder:validation:MaxItems=3` on `History` and `MaxLength=1024` on `SourceError.Message`, with doc comments on every field. Add `ExternalSourceHash` and `Schedulable` so T004 and T005 pass.
- [X] T008 In `operator/api/v1alpha1/synthetictest_types.go`:
  - add `Source *SourceStatus \`json:"source,omitempty"\`` to `SyntheticTestStatus`;
  - add constants `ConditionSourceReady = "SourceReady"`, `ReasonPending = "Pending"` and `ReasonReady = "Ready"` next to the existing `ConditionSourceSupported` in `operator/api/v1alpha1/synthetictest_source.go`;
  - add printer column `+kubebuilder:printcolumn:name="Source",type=string,JSONPath=".status.conditions[?(@.type==\"SourceReady\")].reason"`.
  
  Run `make manifests generate`, and copy the CRD to `charts/downlink/crds/downlinklabs.io_synthetictests.yaml`.
- [X] T009 Create `operator/pkg/redact/redact.go` (in `pkg/`, not `internal/`, so the `source` module can import it) with `Message` and `URL`, moved verbatim from `sanitiseFetchMessage` and `stripURLSecrets` (keep `maxFetchMessageBytes = 1024` behaviour). Change `operator/internal/controller/fetch_failure.go` to call `redact.Message`, and delete the moved functions. T006 and the existing controller tests must pass.
- [X] T010 Make the supported set configurable (implemented as `SyntheticTestReconciler.FetcherEnabled bool`: inline is always supported, git only when enabled; a map added nothing):
  - `SyntheticTestReconciler` gets a field `SupportedSources map[downlinkv1alpha1.SourceType]bool`;
  - the package-level `supportedSourceTypes` in `operator/internal/controller/synthetictest_controller.go` is replaced by it;
  - the unsupported message for `git` becomes `source type "git" is not supported by this installation: fetcher is not enabled` when `git` is absent.
  
  Add the `--fetcher-enabled` flag (default `false` in the binary) to `operator/cmd/main.go`. It builds the set `{inline}`, plus `git` when the flag is set. Update existing tests in `operator/internal/controller/synthetictest_source_support_test.go` to set the field.
- [X] T011 [P] Create the fetcher entrypoint `fetcher/cmd/main.go`:
  - a controller-runtime manager without leader election;
  - the flags listed in Conventions, with defaults `:8080`, `:8081`, `/var/lib/downlink-fetcher`, `1m`, `2m`, `""` and `/etc/downlink-fetcher/signing-key`;
  - exits non-zero if `--public-url` is empty or the signing key file is missing or shorter than 32 bytes;
  - registers the scheme for `downlinkv1alpha1`;
  - starts the manager. Reconciler and HTTP server are wired in US1.
- [X] T012 [P] Create `fetcher/Dockerfile`, built from the repo root (`docker build -f fetcher/Dockerfile .`):
  - builder stage like `api/Dockerfile`: copy `go.work`, `go.work.sum` and the `go.mod`/`go.sum` of `operator/`, `api/` and `fetcher/`; `go work sync && go mod download`; copy `operator/` and `fetcher/`; build `./fetcher/cmd/main.go` to `/downlink-fetcher`;
  - runtime stage `alpine:3.21` with `git` and `ca-certificates` installed, `USER 65532:65532`, `ENTRYPOINT ["/downlink-fetcher"]`.
  
  `fetcher/Makefile` `docker-build` runs that from `..`. Also add `COPY fetcher/go.mod fetcher/go.sum` to `api/Dockerfile` and `operator/Dockerfile` only if `go work sync` fails without them. Check by building both images.
- [X] T013 [P] Add CI for the new module: `.github/workflows/fetcher-test.yml`, modelled on `synthetics-api-test.yml` (paths `fetcher/**`, `operator/api/**`, `operator/pkg/**`; `go-version-file: fetcher/go.mod`; `make test` in `fetcher/`), and `.github/workflows/fetcher-lint.yml`, modelled on `operator-lint.yml`. Add the fetcher image to the GHCR builds:
  - `.github/workflows/dev-build.yml`: `ghcr.io/downlinklabs/downlink-fetcher:sha-<short>` from `file: fetcher/Dockerfile` with context `.`, multi-arch `linux/amd64,linux/arm64`, following the API image steps;
  - `.github/workflows/release.yml`: `:${{ github.ref_name }}` and `:latest`.
- [X] T014 (signing key superseded after the lab quickstart: the fetcher creates and owns `<fullname>-fetcher-signing` via `--signing-key-secret`, with a namespaced Role; the chart no longer renders it) Add the chart:
  - `charts/downlink/values.yaml`: `fetcher.enabled: true`, `fetcher.image: ""`, `fetcher.pollInterval: 1m`, `fetcher.pullTimeout: 2m`, `fetcher.persistence: {enabled: false, size: 1Gi, storageClass: ""}`, `fetcher.resources: {requests: {cpu: 100m, memory: 128Mi}, limits: {memory: 512Mi}}`;
  - a `downlink.fetcherSelectorLabels` helper in `charts/downlink/templates/_helpers.tpl`, following `downlink.apiSelectorLabels`;
  - templates (all wrapped in `{{- if .Values.fetcher.enabled }}`): `fetcher-deployment.yaml` (1 replica, `strategy: Recreate`, args from values, `--public-url=http://{{ include "downlink.fullname" . }}-fetcher.{{ .Release.Namespace }}.svc:8080`, a data volume that is an `emptyDir` or a PVC, the signing key mounted at `/etc/downlink-fetcher`, `readOnlyRootFilesystem`, non-root, probes on `/healthz` and `/readyz`), `fetcher-service.yaml` (ClusterIP, ports 8080 `http` and 8081 `metrics`, no Ingress), `fetcher-serviceaccount.yaml`, `fetcher-clusterrole.yaml` and `fetcher-clusterrolebinding.yaml` (`synthetictests` get/list/watch; `synthetictests/status` patch; `events` create; no `secrets`), `fetcher-pvc.yaml` (when persistence is enabled);
  - `fetcher-signing-secret.yaml`: a Secret `<fullname>-fetcher-signing` with key `signing-key`. It reuses the existing value through `lookup` when present, otherwise `randAlphaNum 48 | b64enc`, and has `helm.sh/resource-policy: keep`;
  - pass `--fetcher-enabled={{ .Values.fetcher.enabled }}` in `charts/downlink/templates/deployment.yaml`.
  
  Run `helm lint charts/downlink` and `helm template` with `fetcher.enabled` true and false.
- [X] T015 [P] Add the kustomize equivalents for raw-manifest installs in `operator/config/fetcher/` (Deployment, Service, ServiceAccount, ClusterRole and Binding, and a Secret generator placeholder documented in the README), and include them from `operator/config/default/kustomization.yaml`. Add `--fetcher-enabled=true` to `operator/config/manager/manager.yaml`.
- [X] T016 (implemented with the suite's existing kustomize `make deploy`, plus `FETCHER_IMG` and a `--poll-interval=10s` patch, instead of a chart install; Describe "Fetcher" in `operator/test/e2e/fetcher_test.go`) Extend kind e2e setup in `operator/test/e2e/e2e_suite_test.go` and `operator/test/utils/utils.go`:
  - install Argo Workflows v3.7 (quick-start manifest pinned to `v3.7.14`) in `BeforeSuite`;
  - build and load the operator, `downlink-fetcher` (from `fetcher/Dockerfile`, context repo root) and a light runner stand-in image (`busybox`, command `sh -c 'ls -R /app/tests && test -f /app/tests/PASS'`) into kind;
  - install the chart from `charts/downlink` with those images and `fetcher.pollInterval=10s`.
  
  Add helpers `InstallArgo()`, `HelmInstallDownlink(values map[string]string)` and `WaitForCondition(kind, ns, name, condType, status string, timeout time.Duration)`.
- [X] T017 [P] Create the in-cluster git fixture under `operator/test/e2e/testdata/gitserver/`:
  - a Dockerfile (`alpine`, `git`, `git-daemon`, `fcgiwrap`, `nginx`) serving smart HTTP for repositories under `/srv/git` on port 80, plus Deployment and Service manifests (`gitserver.gitfixture.svc`);
  - a script `seed.sh <repo> <dir>` that commits a directory and can push further commits (`kubectl exec` driven).
  
  Seed `tests.git` with `suite/PASS`, `suite/a.spec.ts`, `other/PASS` and `single.spec.ts`.

**Checkpoint**: Types, hash, redaction, flag, binary, image, chart and e2e infrastructure are in place, and `make test` passes.

---

## Phase 3: User Story 1 - A public git source runs through the fetcher (Priority: P1) 🎯 MVP

**Goal**: A public http(s) git SyntheticTest becomes `SourceReady=True` with the commit of its ref. Its runs download the prepared `path` from the fetcher, signed, and execute it.

**Independent Test**: kind e2e `It("runs a public git source through the fetcher")`, and quickstart §2 on the lab.

### Tests for User Story 1 ⚠️

- [X] T018 [P] [US1] Write tests in `fetcher/internal/git/resolve_test.go` against a bare repository created in `t.TempDir()` and served over `file://`, and over smart HTTP with `net/http/cgi` running `git http-backend`. Cases:
  - a branch resolves to its full 40-hex commit;
  - a full SHA is returned as is, without a network call (assert through a counting runner);
  - a URL with a scheme other than `http`/`https` returns an `Unknown` error with message `SSH sources require Downlink with git credentials support (#18)` (research R11).
- [X] T019 [P] [US1] Write tests in `fetcher/internal/git/prepare_test.go` with the same fixtures, for `Prepare(ctx, url, sha string, paths []string) (map[string]string /*path→dir*/, error)`:
  - a directory path gives exactly its contents;
  - a file path gives that single file;
  - an empty path gives the repository root without `.git`;
  - two paths in one call do a single fetch (counting runner);
  - `--depth=1 --filter=blob:none` is used.
- [X] T020 [P] [US1] Write tests in `fetcher/internal/fetcher/archive_test.go` for `Archive(dir string, mtime time.Time) ([]byte, digest string, error)`:
  - the same input gives byte-identical output and digest across two calls and across shuffled `os.ReadDir` order;
  - entries are sorted;
  - uid/gid are 0;
  - mode is 0644 or 0755;
  - mtime equals the given time;
  - the root is the directory's content;
  - the digest has the form `sha256:<hex>`.
- [X] T021 [P] [US1] Write tests in `fetcher/internal/fetcher/store_test.go`: `Put(data) digest` stores at `blobs/sha256/<hex>.tar.gz` under the data dir; `Open(digest)` returns the content; putting the same content twice stores one file.
- [X] T022 [P] [US1] Write tests in `fetcher/internal/fetcher/signer_test.go`:
  - `URL(ns, name, revision)` returns `<public-url>/v1/artifacts/<ns>/<name>/<revision>.tar.gz?token=<base64url(HMAC-SHA256(key, "<ns>/<name>/<revision>"))>`;
  - `Verify(ns, name, revision, token)` is true only for that exact triple, false for a token minted for another namespace or revision, and false for an empty token;
  - the comparison uses `hmac.Equal`.
- [X] T023 [P] [US1] Write `httptest` tests in `fetcher/internal/fetcher/server_test.go` for `GET /v1/artifacts/{ns}/{name}/{revision}.tar.gz` (contracts/download-api.md), using a fake lister that returns a SyntheticTest with `status.source.history`:
  - a valid token and a held revision give `200`, `Content-Type: application/gzip`, a `Digest` header and the body;
  - a missing or wrong token gives `403` with an empty body, checked **before** existence (an unknown test with a bad token is still `403`);
  - a valid token for a revision not in history gives `404`;
  - `HEAD` behaves the same without a body;
  - the logger output captured in the test contains no `token=`;
  - `/healthz` returns 200, and `/readyz` returns 200 only after the informer has synced and the data dir is writable.
- [X] T024 [P] [US1] Write tests in `fetcher/internal/fetcher/statuspatch_test.go`: `PatchSource(ctx, c client.Client, test *SyntheticTest, s *SourceStatus)` sends a merge patch whose JSON body is exactly `{"status":{"source":{…}}}`, with no other keys (data-model S5), checked with a recording `client.Client` wrapper. `s == nil` sends `{"status":{"source":null}}`.
- [X] T025 [US1] Write envtest specs in `fetcher/internal/fetcher/controller_test.go` (new envtest suite `suite_test.go` in that package, with `CRDDirectoryPaths` set to `../../../operator/config/crd/bases`) with fake `Resolver` and `Preparer`:
  - **P1**: a new git test gets `status.source` with revision, `sourceHash == ExternalSourceHash(spec.source)`, digest, a signed url, one history entry, and `observedGeneration`.
  - **P5**: an inline test is ignored, and leftover `status.source` is removed.
  - **P7**: an `ssh://` URL or `secretRef` set gives `lastError{Unknown, "SSH sources require Downlink with git credentials support (#18)"}` and no history.
  - Status-only updates do not trigger a reconcile.
- [X] T026 [P] [US1] Write golden-file tests in `operator/pkg/builder/workflow_builder_test.go` with goldens in `operator/pkg/builder/testdata/golden/git-cronworkflow.yaml` and `git-workflow.yaml`, matching contracts/workflow-shape.md:
  - **W1**: the `source-revision` annotation equals the revision in the URL path.
  - **W2**: no ConfigMap volume, no init container, no source output parameter.
  - **W3**: the output is deterministic.
  - **W4**: an empty `status.source.url` returns `ErrSourceNotReady` from both methods.
  - **W5**: existing inline goldens are unchanged.
- [X] T027 [P] [US1] Write envtest cases in `operator/internal/controller/synthetictest_fetcher_test.go`, following contracts/synthetictest-status.md:
  - **R1**: git test with no `status.source` gives `SourceReady=Unknown/Pending`, no CronWorkflow and no inline ConfigMap.
  - **R2**: a revision for the current hash gives `SourceReady=True/Ready` with message `revision <12-char sha> from ref <ref>`, and a CronWorkflow pinned to it.
  - **R7**: with git absent from `SupportedSources`, `SourceSupported=False` with the "fetcher is not enabled" message and no `SourceReady`.
  - **R8**: git → inline removes `SourceReady`, and the inline path works as today.
  - **R9**: inline → git prunes the inline ConfigMaps.
  - **R10**: an inline test's output is unchanged.
- [X] T028 [US1] (written; runs with T041) Write a kind e2e spec in `operator/test/e2e/fetcher_test.go`, `It("runs a public git source through the fetcher")`:
  - apply a SyntheticTest (`url: http://gitserver.gitfixture.svc/tests.git`, `path: suite`, container overridden with the stand-in image);
  - wait for `SourceReady=True`;
  - submit from the CronWorkflow and wait for `Succeeded`;
  - assert `status.source.type=git` and `revision` equal to `git rev-parse main` in the fixture;
  - assert the pod logs list only `suite/` content;
  - repeat with `path: single.spec.ts` (file) and an empty path (root).

### Implementation for User Story 1

- [X] T029 [P] [US1] Implement `fetcher/internal/git/runner.go` with a `commandRunner` interface (`Run(ctx, dir string, env []string, args ...string) (stdout, stderr []byte, err error)`) and an `execRunner` using `exec.CommandContext`. The environment is always `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_LFS_SKIP_SMUDGE=1` and `HOME=<data-dir>/home`.
- [X] T030 [US1] Implement `fetcher/internal/git/resolve.go`: `Resolve(ctx, url, ref string) (string, error)` using `git ls-remote <url> refs/heads/<ref> refs/tags/<ref> refs/tags/<ref>^{} <ref>`, with full-SHA passthrough and scheme checks (research R3, R11). T018 passes.
- [X] T031 [US1] Implement `fetcher/internal/git/prepare.go` (research R4):
  - a bare cache at `<data-dir>/repos/<sha256(url)>.git`;
  - `fetch --depth=1 --filter=blob:none origin <sha>`;
  - `worktree add --no-checkout`, then `sparse-checkout set --no-cone` with the union of paths, then `checkout`;
  - return a directory per path, and remove the worktree afterwards;
  - clean `path` with `path.Clean`.
  
  T019 passes.
- [X] T032 [P] [US1] Implement `fetcher/internal/fetcher/archive.go` (T020).
- [X] T033 [P] [US1] Implement `fetcher/internal/fetcher/store.go`: `Put`, `Open`, `Has` and `Delete`, writing atomically through a temp file and rename (T021).
- [X] T034 [P] [US1] Implement `fetcher/internal/fetcher/signer.go` (T022).
- [X] T035 [P] [US1] Implement `fetcher/internal/fetcher/statuspatch.go` with `PatchSource` (T024).
- [X] T036 [US1] Implement `fetcher/internal/fetcher/server.go`:
  - the download handler from contracts/download-api.md;
  - an access log of method, path without the query string, status, bytes and duration;
  - `/healthz` and `/readyz`.
  
  Wire it into `fetcher/cmd/main.go` as a `manager.Runnable` on `--bind-address`. T023 passes.
- [X] T037 [US1] Implement `fetcher/internal/fetcher/controller.go`, a `Reconciler` over SyntheticTests whose `spec.source.Type()` is `git`, with `GenerationChangedPredicate`. On each reconcile it:
  - computes `ExternalSourceHash`;
  - resolves (`Resolver` interface) and, for a new revision, prepares (`Preparer`), archives with mtime set to the commit time (`git show -s --format=%ct <sha>`), and stores;
  - builds `SourceStatus` with the history entry and signed URL, and calls `PatchSource`;
  - requeues after `--poll-interval`.
  
  Rejected schemes and `secretRef` follow P7. Inline tests with leftover `status.source` get it removed. Wire it in `fetcher/cmd/main.go`. T025 passes.
- [X] T038 [US1] Add to `operator/pkg/builder/workflow_builder.go`:
  - for `SourceTypeGit`: `ErrSourceNotReady` when `test.Status.Source == nil || URL == ""`; otherwise annotations `source-type: git` and `source-revision: <status.source.revision>`, `run` template `inputs.artifacts: [{name: tests, path: /app/tests, http: {url: <status.source.url>}}]`, and no ConfigMap volume or mount;
  - `requireRunnableSource` accepts `git`.
  
  Generate the goldens with the existing update flag and review them. T026 passes.
- [X] T039 [US1] In `operator/internal/controller/synthetictest_controller.go`, for external sources:
  - skip `ensureInlineSourceConfigMap` and prune inline ConfigMaps;
  - derive `SourceReady` from `status.source` with a new pure function `sourceReadyCondition(test) metav1.Condition` in `operator/internal/controller/source_ready.go`, following the data-model table (Pending, Ready and failure rows; failure rows are completed in US3);
  - create the CronWorkflow only when `v1alpha1.Schedulable(test)`, otherwise delete the owned CronWorkflow;
  - leave `SourceReady` unset for inline.
  
  T027 passes.
- [X] T040 [P] [US1] Create the public example: `examples/git-source/example.spec.ts` (one Playwright test against `https://example.com` asserting the title), and replace `operator/config/samples/synthetictest_git.yaml` with a public sample (`url: https://github.com/downlinklabs/downlink.git`, `ref: main`, `path: examples/git-source`, no `secretRef`, `container.image` set to the runner image, with a comment noting #25). Add it to the samples test in `operator/internal/controller/synthetictest_samples_test.go`.
- [X] T041 [US1] Make T028 pass on kind (`make test-e2e`).

**Checkpoint**: The MVP. A public git source runs through the fetcher end to end.

---

## Phase 4: User Story 2 - Every run records the exact revision it ran (Priority: P1)

**Goal**: Branch moves are picked up within one poll interval. Runs are pinned to the revision they were created with, and tags record their commit.

**Independent Test**: kind e2e `It("pins runs and follows the branch")`, and quickstart §3.

### Tests for User Story 2 ⚠️

- [X] T042 [P] [US2] Add cases to `fetcher/internal/git/resolve_test.go`:
  - an annotated tag resolves to the peeled commit (`^{}`), not the tag object;
  - a lightweight tag resolves to its commit;
  - when a branch and a tag share a name, the tag wins (git's order, research R3).
- [X] T043 [P] [US2] Add envtest specs to `fetcher/internal/fetcher/controller_test.go`:
  - **P2**: the same revision at the next poll sends no patch (recording client);
  - **P3**: a new commit prepends to `history`, trims it to 3 (a fourth revision drops the oldest), and updates `url` and `digest` (data-model S1, S3).
- [X] T044 [P] [US2] Add envtest case **R3** to `operator/internal/controller/synthetictest_fetcher_test.go`: when `status.source.revision` changes, the CronWorkflow's `source-revision` annotation and artifact URL change and nothing else in its spec does. Also add **W6** to the builder goldens: two builds with different `status.source` differ only in the annotation and URL.
- [X] T045 [P] [US2] Add a test to `operator/internal/controller/run_source_test.go`: a completed Workflow with `source-type: git`, a declared `source-revision`, a pod node and no fetch failure records `status.source = {git, <sha>}` on its SyntheticTestRun. A failed (test-failure) Workflow of the same shape also records the SHA. No change to `run_source.go` should be needed.
- [X] T046 [US2] (written; runs with T090) Write a kind e2e spec in `operator/test/e2e/fetcher_test.go`, `It("pins runs and follows the branch")`:
  - run once and record SHA A;
  - push a commit with `seed.sh`;
  - wait until `status.source.revision` becomes B (≤ 2 × the 10 s poll);
  - run and assert B;
  - submit a Workflow from a CronWorkflow snapshot taken before the push, and assert it records A;
  - with `ref` set to an annotated tag, assert the recorded revision equals `git rev-parse <tag>^{commit}`.

### Implementation for User Story 2

- [X] T047 [US2] Implement peeled-tag and order handling in `fetcher/internal/git/resolve.go` (T042).
- [X] T048 [US2] Implement the no-op-on-unchanged rule and history trimming in `fetcher/internal/fetcher/controller.go` (T043).
- [X] T049 [US2] Make T044–T046 pass. Fix the builder or reconciler only if the tests expose a gap.

**Checkpoint**: Revisions are exact, pinned and fresh within one poll interval.

---

## Phase 5: User Story 3 - Source problems show on the SyntheticTest, and probes keep running on last good content (Priority: P1)

**Goal**: Pull failures become `SourceReady=False/<Reason>` without affecting runs while the declaration is unchanged. A changed or never-ready declaration is not scheduled, and the trigger API refuses it.

**Independent Test**: kind e2e `It("reports pull failures and keeps last good")`, and quickstart §4.

### Tests for User Story 3 ⚠️

- [X] T050 [P] [US3] Write table tests in `fetcher/internal/git/classify_test.go` for `Classify(step string, stderr []byte, ctxErr error) (FetchFailureReason, message string)`, using the rows of 007's superseded research R6 restricted to public http(s):
  - `couldn't find remote ref`, `repository not found`, `the requested url returned error: 404` and `does not appear to be a git repository` → `NotFound`;
  - `could not resolve host`, `connection refused`, `network is unreachable` and `no route to host` → `Unreachable`;
  - `context.DeadlineExceeded` → `Timeout` with message `pull did not finish within <timeout>`;
  - `authentication failed`, `could not read username`, `terminal prompts disabled` and `returned error: 401`/`403` → `Unauthorized`;
  - anything else → `Unknown`.
  
  Messages go through `redact.Message`.
- [X] T051 [P] [US3] Add cases to `fetcher/internal/git/resolve_test.go` and `prepare_test.go`:
  - ref not found → `NotFound`;
  - an abbreviated SHA (`^[0-9a-f]{7,39}$` with no ref match) → `NotFound` with message `ref <x> looks like an abbreviated commit; use a full commit SHA`;
  - a path missing at the commit → `NotFound` `path "<p>" not found at commit <8-char sha>` for that path only, while other paths in the same call still succeed;
  - an absolute or `..` path → `NotFound` before any network call;
  - a pull exceeding the timeout (a CGI handler that sleeps) → `Timeout`.
- [X] T052 [P] [US3] Add envtest specs to `fetcher/internal/fetcher/controller_test.go`:
  - **P4**: a failing pull with a last good revision patches only `lastError{reason, message, time}`, and `revision` and `history` are unchanged (S2);
  - a later success clears `lastError` (S3);
  - a failure on a never-ready test sets `lastError` with an empty `revision`.
- [X] T053 [P] [US3] Write table tests in `operator/internal/controller/source_ready_test.go` for `sourceReadyCondition`, one row per data-model table row:
  - Pending: absent, or stale hash without an error;
  - `False/<reason>` with `lastError.message`;
  - `False/<reason>` with `; still serving last good revision <12-char sha>`;
  - `True/Ready`;
  - a `lastError` from an older `observedGeneration` than the test's generation → Pending.
- [X] T054 [P] [US3] Add envtest cases to `operator/internal/controller/synthetictest_fetcher_test.go`:
  - **R4**: `lastError` with a revision for the current hash keeps the CronWorkflow on the last good revision and sets `SourceReady=False` with the "still serving" message.
  - **R5**: editing `spec.source.git.ref` while `status.source.sourceHash` is old deletes the CronWorkflow, and `SourceReady` is Pending.
  - **R6**: then setting `status.source` for the new hash recreates the CronWorkflow on the new revision.
- [X] T055 [P] [US3] Write tests in `api/internal/httpapi/handlers_runs_test.go`:
  - triggering a git test that is not `Schedulable` returns `409` with `{"error":"source not ready: <SourceReady message>","code":"source_not_ready"}` and creates no Workflow;
  - a schedulable git test returns `202` and the created Workflow carries the declared revision and artifact URL;
  - the builder returning `ErrSourceNotReady` also maps to `409 source_not_ready`.
- [X] T056 [US3] (written; runs with T061) Write a kind e2e spec, `It("reports pull failures and keeps last good")`:
  - (a) a ready test, then the fixture Deployment scaled to 0 for 3 polls: `SourceReady=False/Unreachable` with "still serving", and runs keep `Succeeded` on the last good SHA;
  - (b) scale back up: `Ready=True`;
  - (c) edit to `ref: no-such-branch`: `False/NotFound`, the CronWorkflow is deleted, and trigger returns 409;
  - (d) `path: nope`: `NotFound`;
  - (e) a new test with `url: http://nope.invalid/x.git`: `Unreachable` and no CronWorkflow;
  - (f) a fixture route that hangs, with the fetcher restarted with `--pull-timeout=5s`: `Timeout`.

### Implementation for User Story 3

- [X] T057 [US3] Implement `fetcher/internal/git/classify.go` (T050), and apply it in `resolve.go` and `prepare.go`, with the abbreviated-SHA, path and timeout rules (T051). The pull context is bounded by `--pull-timeout`.
- [X] T058 [US3] Implement the failure path in `fetcher/internal/fetcher/controller.go`: set `lastError` without touching `revision` or `history`, and clear it on success (T052).
- [X] T059 [US3] Complete `sourceReadyCondition` in `operator/internal/controller/source_ready.go` (T053), and the CronWorkflow pin/keep/delete logic in `operator/internal/controller/synthetictest_controller.go` (T054).
- [X] T060 [US3] In `api/internal/httpapi/handlers_runs.go`, before building, return `409 source_not_ready` when `spec.source.Type()` is external and `!v1alpha1.Schedulable(&test)`. Use the `SourceReady` condition message, and map `builder.ErrSourceNotReady` to the same response (T055).
- [X] T061 [US3] Make T056 pass on kind.

**Checkpoint**: All P1 stories are done. Pull problems are visible and do not break probes.

---

## Phase 6: User Story 4 - Runs that cannot download are classified as fetch failures (Priority: P2)

**Goal**: A failed download from the fetcher becomes `SourceFetchFailed` with the right reason. After a restart the server prepares content again by itself.

**Independent Test**: kind e2e `It("classifies download failures and recovers after restart")`, and quickstart §5.

### Tests for User Story 4 ⚠️

- [X] T062 [P] [US4] Add seeded entries to `operator/internal/controller/testdata/argo-messages.yaml` (research R8), each with `reason`:
  - `fetcher-connection-refused` → `Unreachable`;
  - `fetcher-no-such-host` → `Unreachable`;
  - `fetcher-404` (`failed to load artifacts: failed to load artifact "tests": 404 Not Found`) → `NotFound`;
  - `fetcher-403` (`… loading content from http://downlink-fetcher.downlink.svc:8080/v1/artifacts/a/b/abc.tar.gz?token=Qm9 failed with reason: 403 Forbidden`) → `Unauthorized`;
  - `fetcher-client-timeout` (`… Client.Timeout exceeded while awaiting headers`) → `Timeout`.
  
  Extend the fixture test in `operator/internal/controller/fetch_failure_test.go` to assert that no stored message contains `token=`.
- [X] T063 [P] [US4] Add an envtest spec to `fetcher/internal/fetcher/controller_test.go`: when the store is missing a blob referenced by `status.source.history`, startup (`Runnable` start hook) re-prepares that exact revision through the `Preparer`, with no re-resolve, and `Has(digest)` becomes true (data-model S4, FR-007).
- [X] T064 [US4] (written; runs with T067) Write a kind e2e spec, `It("classifies download failures and recovers after restart")`:
  - scale `downlink-fetcher` to 0, submit a run, and assert `SourceFetchFailed/Unreachable`, empty revision, `main` container never started, and `synthetic_source_fetch_failures_total{source_type="git",reason="Unreachable"}` up by 1;
  - scale to 1 (emptyDir, so the cache is lost), wait for re-preparation in the logs, and assert the next run `Succeeded` on the same SHA.

### Implementation for User Story 4

- [X] T065 [US4] Add `client.timeout exceeded` to the `Timeout` rule in `operator/internal/controller/fetch_failure.go` `reasonRules`, so T062 passes.
- [X] T066 [US4] Implement startup re-preparation in `fetcher/internal/fetcher/controller.go`, as a `manager.Runnable` that lists external-source SyntheticTests after the cache syncs (T063). `/readyz` does not wait for it.
- [X] T067 [US4] Make T064 pass on kind.

---

## Phase 7: User Story 5 - One pull serves many tests (Priority: P2)

**Goal**: One check per distinct source per interval, and one download per new commit, however many tests share the source.

**Independent Test**: kind e2e `It("shares checks and pulls across tests")`, and quickstart §7.

### Tests for User Story 5 ⚠️

- [X] T068 [P] [US5] Write tests in `fetcher/internal/fetcher/resolver_test.go` for `CachingResolver`:
  - the key is `git|<url>|<ref>` (url normalised: lowercase scheme and host, trailing `.git` and `/` kept as given);
  - 10 concurrent `Resolve` calls for one key invoke the inner resolver once (`singleflight`);
  - a second call within the TTL (the poll interval) is served from cache, including cached errors;
  - after the TTL it calls through again.
- [X] T069 [P] [US5] Add an envtest spec to `fetcher/internal/fetcher/controller_test.go`: 10 tests sharing a key with different `path`s give one `Resolve` and one `Prepare` call (with all 10 paths) per new revision, and each test gets its own history entry, URL and token.
- [X] T070 [P] [US5] Write tests in `fetcher/internal/fetcher/metrics_test.go` for `downlink_fetcher_checks_total{source_type,outcome}` (incremented once per key check, with outcome `unchanged`, `updated` or a reason) and `downlink_fetcher_pulls_total{source_type,outcome}`. Assert that no metric has labels other than those listed in contracts/metrics.md.
- [X] T071 [US5] (written; runs with T090. Pulls count only real commit fetches: a commit already in the cache repo is not fetched again) Write a kind e2e spec, `It("shares checks and pulls across tests")`: 10 tests on one key with `schedule: "* * * * *"`. Over 3 polls with one push, `checks_total` rose by ≤ 4 and `pulls_total{outcome="success"}` by 2 (initial plus push), and all runs `Succeeded`.

### Implementation for User Story 5

- [X] T072 [US5] Implement `fetcher/internal/fetcher/resolver.go` (`CachingResolver` wrapping the git resolver, using `singleflight.Group` and a TTL map) and wire it in `fetcher/cmd/main.go` (T068).
- [X] T073 [US5] Batch preparation per key in `fetcher/internal/fetcher/controller.go`: before calling `Prepare`, collect the paths of all tests sharing the key from the informer cache (T069).
- [X] T074 [US5] Implement the checks and pulls counters in `fetcher/internal/fetcher/metrics.go`, registered on the metrics server at `--metrics-bind-address` (T070), and make T071 pass.

---

## Phase 8: User Story 6 - A team's prepared content is only available to its own runs (Priority: P2)

**Goal**: Downloads from anything other than the owning test's runs are refused.

**Independent Test**: kind e2e `It("refuses downloads from other namespaces")`, and quickstart §6.

### Tests for User Story 6 ⚠️

- [X] T075 [P] [US6] Add cases to `fetcher/internal/fetcher/server_test.go`:
  - a token minted for `ns-a/test/rev` used on the path `ns-b/test/rev` → 403;
  - a token for `rev1` used on `rev2` → 403;
  - a truncated or extra-padded token → 403;
  - a missing `token` → 403;
  - response bodies and headers for 403 are identical across these cases (no existence oracle).
- [X] T076 [P] [US6] Add an envtest spec to `fetcher/internal/fetcher/controller_test.go`: two tests with identical git blocks in different namespaces get different URLs and tokens, and both reference the same blob digest (deduplication on disk, separate access).
- [X] T077 [US6] (written; runs with T090) Write a kind e2e spec, `It("refuses downloads from other namespaces")`:
  - from a `curlimages/curl` pod in another namespace: the URL without a token, with a bogus token, and with a valid token re-pathed to its own namespace each return 403;
  - from a run of the owning test: 200 (covered by T028).

### Implementation for User Story 6

- [X] T078 [US6] Make T075–T077 pass. Implementation should already exist from T034 and T036; fix any gap there. Add an optional NetworkPolicy template `charts/downlink/templates/fetcher-networkpolicy.yaml` (`fetcher.networkPolicy.enabled: false`, allowing ingress on 8080 from all namespaces and on 8081 from the metrics namespace). It is defence in depth, not the control.

---

## Phase 9: User Story 7 - Operators can see the fetcher's health (Priority: P3)

**Goal**: Revision age, download and storage metrics, plus documented alerts.

**Independent Test**: quickstart §4f (age rises above 600 s during a 10-minute failure) and §7.

### Tests for User Story 7 ⚠️

- [X] T079 [P] [US7] Add tests to `fetcher/internal/fetcher/metrics_test.go`:
  - `downlink_fetcher_revision_age_seconds{namespace,test_name}` equals `now - last successful check` (injected clock), grows while checks fail, and is deleted when the test is deleted or switched to inline;
  - `downlink_fetcher_download_requests_total{code}` increments for 200, 403 and 404;
  - `downlink_fetcher_store_bytes` reflects `Put` and `Delete`.

### Implementation for User Story 7

- [X] T080 [US7] Implement the age gauge (from the in-memory last-success map in `controller.go`), the download counter (in the `server.go` handler) and the store gauge (in `store.go`), in `fetcher/internal/fetcher/metrics.go` (T079).
- [X] T081 [P] [US7] Add the fetcher metrics port to the ServiceMonitor in `charts/downlink/templates/servicemonitor.yaml` when `fetcher.enabled` and `metrics.serviceMonitor.enabled` are set.

---

## Phase 10: Garbage collection (supports FR-006; part of US2 and US4 completeness)

- [X] T082 [P] [US2] (GC runs every 10 minutes with a one-poll-interval grace period for blobs not yet referenced, instead of after each reconcile) Write tests in `fetcher/internal/fetcher/gc_test.go`: `GC(ctx)` deletes blobs not referenced by any SyntheticTest's `status.source.history`, keeps all referenced ones, and deletes `repos/<hash>.git` for keys no test uses. It runs after each reconcile that changed history, and every 10 minutes.
- [X] T083 [US2] Implement `fetcher/internal/fetcher/gc.go` and wire it as a periodic `manager.Runnable` (T082).

---

## Phase 11: Polish & Cross-Cutting Concerns

- [X] T084 [P] Write `packages/docs/src/content/docs/guides/fetcher.md` (FR-022) covering:
  - the fetcher's role and diagram (pull → prepare → serve → run);
  - installation values (`fetcher.*`) and raw-manifest notes;
  - the poll interval and the delay after a push;
  - `SourceReady` reasons with typical causes and fixes;
  - last-good behaviour, and when scheduling stops;
  - remaining run-level fetch failures (`Unreachable`/`NotFound` during outages or restarts);
  - signed URLs and download access (with the optional NetworkPolicy);
  - the metrics and the two alerts from contracts/metrics.md;
  - the #25 note on triggered runs needing `container.image`;
  - upgrade: apply the updated CRD before `helm upgrade`.
  
  Link it from `packages/docs/src/content/docs/guides/fetch-failures.md`.
- [X] T085 [P] Write `decisions/0012-fetcher.md` (FR-023): context (why runs should not pull, and why the operator cannot), the decision (separate Deployment, state in `SyntheticTest.status.source` with one writer per field, signed URLs, the poll interval, last good), the alternatives (in-pod fetch step, Argo git artifact, `SourceArtifact` CRD deferred, Flux), and consequences.
- [X] T086 [P] Amend `decisions/0011-synthetictest-source-union.md`:
  - external sources declare their revision at run creation from `status.source.revision`;
  - pull problems are reported on `SourceReady`;
  - run-level fetch failures are limited to downloads from the fetcher (input-artifact channel);
  - git is supported when the fetcher is enabled.
  
  Add an "Amended 2026-12-20 (#30)" status line.
- [X] T087 [P] Add terms to `CONTEXT.md`: **Fetcher**, **Prepared Source**, **Source Ready**, each with an _Avoid_ line, following existing entries.
- [X] T088 [P] Update `README.md` and `packages/docs/src/content/docs/getting-started/installation.mdx` with the new image and `fetcher.*` values.
- [X] T089 Run `make lint` in `operator/` and `go vet ./...` in `api/`, and fix any findings. Run `helm lint charts/downlink`.
- [X] T090 (8/8 specs passed on kind in CI, run 51140477951 on 80a5d60) Run the full kind e2e (`make test-e2e`) and confirm every spec from T028, T046, T056, T064, T071 and T077 passes.
- [X] T091 (run 2026-12-22 on sha-7028431; see quickstart-results.md; finding 6 open) Deploy a `sha-<short>` dev build to the lab (`the-grid`) through `downlinklabs/lab` `gitops/workloads/downlink/` (chart dependency, image tags, `downlink.fetcher.image`), after applying the updated CRD with `kubectl apply`. Run `specs/006-fetcher/quickstart.md` §2–§8, and record results in `specs/006-fetcher/quickstart-results.md`.
- [ ] T092 (partial: fetcher-no-endpoints captured, 403 confirmed; 404 and client timeout still seeded) Replace the seeded HTTP-artifact entries in `operator/internal/controller/testdata/argo-messages.yaml` with messages captured in quickstart §5. Set `provisional: false` if every entry is now captured, and re-run `make test`.

---

## Dependencies & Execution Order

### Phase dependencies

- **Setup (Phase 1)** → **Foundational (Phase 2)** → user stories.
- **US1 (Phase 3)** blocks every later story: it creates the reconciler, server, builder branch and e2e baseline they all extend.
- **US2, US3** (P1) can proceed in parallel after US1. They touch the same files (`controller.go`, `resolve.go`, the reconciler), so coordinate or run them in sequence: US2, then US3.
- **US4, US5, US6** (P2) each depend only on US1, and touch mostly separate files (`fetch_failure.go`, `resolver.go`, `server.go`).
- **US7** (P3) depends on US5's metrics registration (T074).
- **GC (Phase 10)** after US2 (history trimming).
- **Polish (Phase 11)** after all desired stories. T091 needs T013 (dev-build image) and T014 (chart).

### Within each story

Tests first (they must fail), then implementation, then e2e.

### Parallel opportunities

- Phase 2: T004–T006 together; then T011, T012, T013, T015 and T017 in parallel with T007–T010.
- US1: T018–T024, T026 and T027 together; then T029, T032, T033, T034 and T035 together; T030 → T031; T036 and T037 after their dependencies; T040 any time.
- P2 stories US4, US5 and US6 can run in parallel with each other after US1.
- Polish: T084–T088 together.

### Parallel example: User Story 1

```text
# Tests (all [P]):
T018 resolve_test.go   T019 prepare_test.go   T020 archive_test.go   T021 store_test.go
T022 signer_test.go    T023 server_test.go    T024 statuspatch_test.go
T026 builder goldens   T027 operator envtest R1/R2/R7–R10

# Then implementation (all [P]):
T029 runner.go   T032 archive.go   T033 store.go   T034 signer.go   T035 statuspatch.go
```

## Implementation Strategy

### MVP first (User Story 1)

1. Phase 1 and Phase 2.
2. Phase 3 (US1): stop and validate with T041 on kind and quickstart §2 on the lab.

### Incremental delivery

1. US1: public git runs through the server.
2. US2: exact, pinned, fresh revisions.
3. US3: pull failures on the SyntheticTest, with last good. **All P1 stories are complete here; this is the minimum shippable version.**
4. US4–US6: download failures, sharing, access control.
5. US7 and GC: operability.
6. Polish: docs, ADRs, lab quickstart.

### Notes

- Do not merge with US6 incomplete, even though it is P2. Shipping signed URLs without the refusal tests (T075–T077) leaves FR-008 unverified.
- #25 is out of scope. The sample and the e2e set `container.image`.
- 007 (#18) builds on this: it adds `secrets` RBAC, credentials in `git/`, SSH and host keys, and a `secretRef` component in the source key.
