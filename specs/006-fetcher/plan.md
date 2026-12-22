# Implementation Plan: Fetcher

**Branch**: `006-fetcher` | **Date**: 2026-12-20 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/006-fetcher/spec.md`

## Summary

Add `downlink-fetcher`, a separate Go module (`fetcher/`, `github.com/downlinklabs/downlink/fetcher`) in the existing Go workspace, shipped as its own image and Deployment. It pulls test content for external sources, caches it per revision, and serves it to runs over a cluster-internal HTTP endpoint with signed URLs (research R1, R6). There is no new CRD. The fetcher writes only `SyntheticTest.status.source` (revision, source hash, signed URL, three-entry history, `lastError`) with a patch limited to that key. The operator derives a `SourceReady` condition and the schedulable decision from it, so each status field has one writer (R1, data model).

The fetcher checks each distinct source once per poll interval with `git ls-remote` (default 1 minute), and on a new commit does one shallow, blobless, sparse fetch. It writes a deterministic tarball per `path` into a content-addressed store and keeps three revisions per test (R2–R5).

The operator schedules only while there is prepared content for the current source declaration, so a pull failure with an unchanged declaration keeps running on the last good revision (R9). The CronWorkflow pins each run to a revision: a declared `source-revision` annotation plus an Argo HTTP input artifact, which Argo untars into `/app/tests` (R7). Run recording therefore needs no change. Download failures land in 005's existing input-artifact channel (R8).

This feature proves the design with public git over http(s). Credentials and SSH are 007.

## Technical Context

**Language/Version**: Go 1.26 (operator, fetcher, API server)

**Primary Dependencies**: controller-runtime v0.21.0, argo-workflows/v3 v3.7.14 (types), prometheus/client_golang, `golang.org/x/sync/singleflight`; git CLI ≥ 2.40 in the fetcher image (alpine)

**Storage**: Kubernetes API (additive SyntheticTest status: `status.source`, `SourceReady`). The fetcher's data dir is an `emptyDir` by default, or a PVC via chart option. The store is content-addressed.

**Testing**:

- Unit: resolver against a local bare repository (`file://`) and an `httptest` smart-HTTP server; archive determinism; signed-URL verification; GC; builder golden files; classifier fixtures.
- envtest: operator reconciler cases R1–R10, and the fetcher reconciler P1–P7 with a fake puller.
- `go test` for the API server.
- kind e2e (`make test-e2e`): Argo v3.7, the chart from the tree, and an in-cluster `git http-backend` fixture.
- Manual quickstart on the lab cluster `the-grid`.

**Target Platform**: Kubernetes with Argo Workflows v3.7; `linux/amd64` + `linux/arm64` images on GHCR

**Project Type**: Kubernetes operator, HTTP API server, plus a new fetcher, as three Go modules in one workspace (`operator/`, `api/`, `fetcher/`)

**Performance Goals**:

- A check with no new commit costs one `ls-remote` per distinct source per interval.
- A run's download of a typical test directory (< 10 MB) from the in-cluster server takes under 2 s.
- The fetcher handles 500 SyntheticTests at 1-minute polling on a 100m CPU / 128 Mi request.

**Constraints**:

- No `SyntheticTest.spec` changes. The CRD and status changes are additive (v1alpha1, MINOR).
- `WorkflowBuilder` stays pure: it reads `status.source`, makes no API calls, and its interface is unchanged.
- Inline output is unchanged byte for byte.
- No Ingress for the fetcher.
- Signed-URL tokens never appear in logs or messages.

**Scale/Scope**: One new binary and image, one new CRD, reconciler changes in the operator, one builder branch, one API handler change, chart additions, metrics, samples, a docs page, a new ADR and the ADR 0011 amendment.

## Constitution Check

_GATE: Must pass before Phase 0 research. Re-check after Phase 1 design._

| Principle                      | Status | Notes                                                                                                                                                                                                                                                                       |
| ------------------------------ | ------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| I. Kubernetes-Native           | ✅     | Declared in the existing SyntheticTest, with state in its status. The fetcher writes only `status.source`; the operator stays the only writer of conditions and owned objects. |
| II. Workflow Delegation        | ✅     | Runs still execute only through Argo CronWorkflows and Workflows. Pulling source is artifact lifecycle, done outside both the run and the operator's reconcile path. Spec translation stays in `WorkflowBuilder`.                                                           |
| III. Test-First                | ✅     | Failing tests first: builder goldens (W1–W6), reconciler cases (R1–R10, P1–P7), status invariants (S1–S6, including the exact patch body), resolver ref order, archive determinism, signed URLs, GC, HTTP fixtures, trigger 409, and e2e on kind. |
| IV. GitOps Compatibility       | ✅     | No new spec fields. `fetcher.*` chart values are install-level settings, like `runner.image`. Status is not tracked by GitOps tools, so there is no drift. |
| V. Observability by Default    | ✅     | Runner metrics unchanged. Adds fetcher metrics (contracts/metrics.md). Run-level fetch failures keep using 005's counter.                                                                                                                                             |
| Single Responsibility          | ✅     | Fetcher (its own module): pull, prepare, serve. Operator: lifecycle and scheduling decisions. Builder: translation. Resolver, preparer, store, signer and GC are separate units.                                                                                                       |
| Open/Closed                    | ✅     | Bucket and OCI add a backend behind a `Backend` interface and reuse `status.source`. The operator, builder and run recording stay as they are. |
| Liskov / Interface Segregation | ✅     | `WorkflowBuilder` interface unchanged. The source reconciler depends on narrow `Resolver`, `Preparer`, `Store` and `Signer` interfaces. Fakes in tests honour the same contracts.                                                                                           |
| Dependency Inversion           | ✅     | All of the above are injected. The fetcher's main wires the concrete git implementations.                                                                                                                                                                             |
| Self-Documenting Code          | ✅     | One expected comment: why tarball mtimes are fixed to the commit time (determinism), which is a deliberate oddity.                                                                                                                                                          |

**Technology Stack note**: the constitution still says ECR. Images go to GHCR per the project decision, so this is not a violation by this feature. The stack list gains a component ("fetcher"). The constitution's Technology Stack section should be updated in a separate PATCH amendment.

**Post-design re-check**: still passing. Two changes cross into earlier features, neither a violation:

1. ADR 0011's obligations move for external sources. The revision is **declared** at run creation, not reported by a fetch step, and pull problems move to `SourceReady`. ADR 0011 is amended and a new ADR 0012 is written (FR-023).
2. 003's hard-coded supported set becomes configuration (`--fetcher-enabled`).
3. SyntheticTest status gains a second writer, the fetcher, on one key only (`status.source`). This follows the existing precedent of the run reconciler owning the last-run fields. A dedicated CRD was considered and deferred (research R1).

## Project Structure

### Documentation (this feature)

```text
specs/006-fetcher/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── sourceartifact-crd.md
│   ├── synthetictest-status.md
│   ├── workflow-shape.md
│   ├── download-api.md
│   └── metrics.md
├── checklists/requirements.md
└── tasks.md                  # /speckit-tasks
```

### Source Code (repository root)

```text
go.work                                  # + ./fetcher
fetcher/                                  # NEW Go module github.com/downlinklabs/downlink/fetcher
├── go.mod                               # controller-runtime, client_golang, x/sync; operator types via go.work
├── Dockerfile                           # built from repo root, like api/Dockerfile; alpine + git
├── Makefile                             # test (envtest, CRDs from ../operator/config/crd/bases), lint, docker-build
├── .golangci.yml                        # copy of operator/.golangci.yml
├── cmd/main.go                          # downlink-fetcher entrypoint
└── internal/
    ├── fetcher/
    │   ├── controller.go                # reconciler over external-source SyntheticTests (P1–P7), requeue, startup re-prepare
    │   ├── resolver.go                  # source key, singleflight + TTL cache
    │   ├── archive.go                   # deterministic tar.gz
    │   ├── store.go                     # content-addressed blobs
    │   ├── gc.go
    │   ├── signer.go                    # HMAC signed URLs
    │   ├── server.go                    # download HTTP API, health, no-query logging
    │   ├── statuspatch.go               # the only status write: {"status":{"source":…}} (S5)
    │   └── metrics.go
    └── git/                             # ls-remote, blobless sparse fetch, path checks, error → reason
operator/
├── api/v1alpha1/
│   ├── synthetictest_source_status.go   # NEW status.source types, ExternalSourceHash, Schedulable (imported by fetcher/ and api/)
│   └── synthetictest_types.go           # + status.source, SourceReady constants, Source printer column
├── cmd/main.go                          # --fetcher-enabled
├── pkg/redact/                          # NEW: sanitiser moved out of internal/controller so fetcher/ can import it
├── internal/controller/
│   ├── synthetictest_controller.go      # derive SourceReady, schedulable rule, CronWorkflow pin/delete
│   ├── source_ready.go                  # NEW sourceReadyCondition
│   ├── fetch_failure.go                 # uses pkg/redact; + timeout rule
│   └── testdata/argo-messages.yaml      # + HTTP artifact entries
├── pkg/builder/workflow_builder.go      # external-source branch (W1–W6), ErrSourceNotReady
├── config/
│   ├── crd/bases/downlinklabs.io_synthetictests.yaml   # regenerated (status additions)
│   ├── fetcher/                          # NEW kustomize: Deployment, Service, RBAC (install manifests stay with the operator's config)
│   └── samples/synthetictest_git.yaml   # public example
└── test/e2e/
    ├── e2e_suite_test.go                # + Argo v3.7, builds fetcher/Dockerfile, chart install, git fixture
    ├── fetcher_test.go            # NEW
    └── testdata/gitserver/              # NEW git http-backend fixture + seed repo
api/internal/httpapi/handlers_runs.go    # 409 source_not_ready
charts/downlink/
├── crds/                                # regenerated SyntheticTest CRD
├── values.yaml                          # fetcher.*
└── templates/fetcher-*.yaml              # NEW Deployment, Service, SA, ClusterRole(+Binding), signing Secret
.github/workflows/
├── fetcher-test.yml                      # NEW, modelled on synthetics-api-test.yml (paths: fetcher/**, operator/api/**, operator/pkg/redact/**)
├── fetcher-lint.yml                      # NEW, modelled on operator-lint.yml
└── {dev-build,release}.yml              # build/push downlink-fetcher from fetcher/Dockerfile
examples/git-source/                     # NEW minimal public test
packages/docs/src/content/docs/guides/fetcher.md   # NEW (FR-022)
decisions/0012-fetcher.md          # NEW ADR
decisions/0011-synthetictest-source-union.md   # amended
CONTEXT.md                               # Fetcher, Prepared Source terms
```

**Structure Decision**: The fetcher is its own Go module, `fetcher/`, added to `go.work` alongside `api/` and `operator/`, and follows the `api/` module's pattern. It has its own `go.mod`, a Dockerfile built from the repo root that copies the workspace, and its own test and lint workflows. It imports the operator's public packages through the workspace: `operator/api/v1alpha1` for the types, `ExternalSourceHash` and `Schedulable`, and `operator/pkg/redact`. It never imports `operator/internal/...`, which Go forbids across modules, so the sanitiser moves from `internal/controller` to `pkg/redact`. Keeping it a separate module keeps its dependencies (git tooling, the HTTP server) out of the operator, and lets it be tested, linted and released on its own. The image and chart version still follow the operator `VERSION`.

## Risks and follow-ups

- **#25** (the trigger API builder has no runner image or Pushgateway URL): not widened by this feature, but triggered runs need `spec.container.image` until it is fixed. Recommendation: fix #25 before or alongside this feature by passing `--runner-image` and `--pushgateway-url` to the API, since the trigger path is being touched anyway.
- **Fetching by SHA** relies on host support (protocol v2 or `allowReachableSHA1InWant`). GitHub, GitLab and Bitbucket support it. Other hosts fail `NotFound` with a documented hint.
- **Single replica**: while the server is down, runs fail `Unreachable`, which is visible on the existing fetch-failure metric. HA is a later feature.

## Complexity Tracking

| Addition                          | Why needed                                                                                                                      | Simpler alternative rejected because                                                                                                                   |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| New component (`downlink-fetcher`) | Pulling and caching once per revision, credentials held in one place, git host outages not failing probes (spec clarifications) | An in-pod fetch step per run puts credentials in every run pod and hits the host on every run. Fetching in the operator cannot get content into run pods. |

