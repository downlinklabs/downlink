# 11. SyntheticTest source union

Date: 2026-12-10

## Status

Accepted. Amends [0008](0008-configmap-as-inline-test-source.md). Amended 2026-12-14 (#16): how a revision is reported and recorded. Amended 2026-12-21 (#30): external sources are prepared by the fetcher ([0012](0012-fetcher.md)); git is supported when it is enabled.

## Context

Inline test code (ADR 0008) caps a SyntheticTest at a single file of about 1 MB and makes teams copy tests out of the repositories, buckets and registries where they already live. Epic #14 lets Downlink read tests from storage teams already own. Before any fetcher can be built, the API needs one agreed place to declare where a test's code comes from, and a contract every fetcher keeps so that runs stay comparable across source types.

## Decision

`SyntheticTest.spec.source` is a union. Exactly one of `inline`, `git`, `bucket` or `oci` must be set. A CEL rule on the CRD enforces this at admission, and `spec.source` is required.

- `inline` keeps its existing string type. Changing its type would be a breaking change, and keeping it means every existing SyntheticTest stays valid with no conversion.
- `git` takes `url`, `ref` (default `main`), `path` (default: repository root) and `secretRef`.
- `bucket` takes `provider` (`s3`, `gcs` or `azure`), `url`, and at most one of `serviceAccountName` or `secretRef`.
- `oci` takes `ref` and `pullSecrets`.
- There is no `configMap` source type. The operator already renders inline tests into a ConfigMap, so a separate type would add nothing.
- Argo Workflows artifact fields are not exposed. The operator translates each source type internally, and that translation can change without an API change.
- Credentials never appear in the SyntheticTest. Workload identity through a ServiceAccount comes first, and a reference to a Secret in the same namespace is the fallback.

The schema lands before the fetchers. The operator sets a `SourceSupported` status condition on every SyntheticTest. For a source type it cannot yet fetch, the condition is `False` with reason `UnsupportedSourceType`, the operator deletes any CronWorkflow it owns for that test, and it schedules nothing. Each fetcher (#18 git, #19 bucket, #20 oci) adds its type to the operator's supported set. Git is supported when the fetcher (ADR 0012) is enabled (`--fetcher-enabled`). Otherwise the condition message says the fetcher is not enabled.

## Source contract

Every source type, current and future, MUST meet this contract.

### Obligations

1. **Place the tests.** Before the test step starts, the source writes the Playwright test files into the runner's test directory (today `/app/tests`). The source owns that directory's contents. Nothing else writes there.
2. **Report a revision.** The source produces one revision string that identifies exactly the content it placed. Running the same revision twice runs the same tests.

   | Source type | Revision |
   |-------------|----------|
   | `inline` | Content hash of the inline string (for example `sha256:<hex>`) |
   | `git` | Resolved commit SHA |
   | `bucket` | Object version/generation or ETag of the fetched content |
   | `oci` | Manifest digest (`sha256:<hex>`) |

   A source reports its revision through one of two channels:

   - **Declared**: `WorkflowBuilder` sets the Workflow annotation `downlinklabs.io/source-revision` when the content is pinned before the run starts: the inline content hash, or, for sources prepared by the fetcher (ADR 0012), `SyntheticTest.status.source.revision`, which is the git commit the run will download.
   - **Reported**: a fetch step emits an Argo output parameter named `source-revision` once it knows the resolved revision (git branch to commit SHA, bucket prefix to manifest hash, OCI tag to digest). A reported revision takes precedence over a declared one. A fetch step that fails MUST NOT emit it.

   `WorkflowBuilder` also sets `downlinklabs.io/source-type` on every Workflow. When the Workflow completes, the operator records both on `SyntheticTestRun.status.source.type` and `.revision`, with no source-type-specific code. The revision is never a mutable name (branch, tag, `latest`). It is left empty when the run ended before content was placed: no reported revision, and for a declared one, no test pod was created. Two runs with the same type and revision executed byte-identical test content. Runs created before this was added have no `status.source` and are not backfilled.
   For sources prepared by the fetcher, a ref is resolved by the fetcher, not by the run. The run's revision is fixed when the run is created, so a later commit only affects later runs.
3. **Finish with a clear outcome.** The source either succeeds (tests placed, revision reported) or fails with a reason from this fixed set: `Unauthorized`, `NotFound`, `Timeout`, `Unreachable`, `InvalidBundle`, `UnsupportedMediaType`, `Unknown`. A failed fetch MUST NOT start the test step, and it MUST be distinguishable from a test failure.

   A source makes its failure recognisable in one of two shapes:

   - **Dedicated fetch step.** The step's template is named `fetch-source`, and the test step depends on it succeeding. On failure it writes `source-fetch-reason` (and optionally `source-fetch-message`) as Argo output parameters, then exits non-zero. A failed `fetch-source` step that reports nothing is still a fetch failure; its reason is inferred from the Argo message or set to `Unknown`.
   - **Input artifact on the test pod.** Tests are an Argo input artifact on the `run` template. When the `run` template declares input artifacts and its node fails in Argo's `init` container (the node message starts with `init:`), the operator treats the run as a fetch failure and maps the message to a reason, or `Unknown`. A fetcher using this shape MUST add captured Argo messages for its provider's common failures to `operator/internal/controller/testdata/argo-messages.yaml`, each with the reason it must map to.

   Precedence: a reported `source-fetch-reason` on any node, then a failed `fetch-source` node, then an input-artifact failure on the `run` node. An unrecognised reported reason is recorded as `Unknown`.

   For sources prepared by the fetcher, pull problems (bad ref, missing path, unreachable or slow host) are reported on the SyntheticTest's `SourceReady` condition with the same reason set, not as failed runs. Runs keep using the last good revision while the source declaration is unchanged. Only a failed download from the fetcher makes a run fetch-fail, through the input-artifact shape.

   A fetch-failed run ends in the SyntheticTestRun phase `SourceFetchFailed`, with `status.fetchFailure.{reason,message}` (the message stripped of credentials and URL query strings), an empty `status.source.revision` even when a revision was declared, no probe histogram observation, and one increment of `synthetic_source_fetch_failures_total`. Inline sources are not fetched and never produce it.

### Non-obligations

- A source does not validate that the content is a valid Playwright suite. That shows up as a test failure.
- A source does not cache between runs unless its own fetcher chooses to. The fetcher (ADR 0012) does: it pulls each revision once and serves it to every run.

### Credentials

A source needing credentials uses, in order: the pod's ServiceAccount (workload identity), then a referenced Secret in the SyntheticTest's namespace. Credential values never appear in the SyntheticTest.

## Consequences

- Existing inline SyntheticTests keep working unchanged.
- A SyntheticTest with no source, or with an empty `inline`, is now rejected at admission. Such resources already failed to build a CronWorkflow before this change, so none of them were running.
- Unknown fields under `spec.source` are rejected for clients that use strict field validation (kubectl, Argo CD, Flux). Other clients have them silently pruned.
- Helm does not upgrade CRDs from `charts/downlink/crds`. Upgrading installs must apply the new CRD with `kubectl apply` before `helm upgrade`.
- Bucket and OCI SyntheticTests can be declared now but do not run until their fetchers ship. The `SourceSupported` condition makes that visible. Git runs through the fetcher (ADR 0012).

Related: #14 (epic), #15 (this schema), #16 (resolved revision), #17 (fetch failure classification), #18 (git), #19 (bucket), #20 (oci), #30 (fetcher).
