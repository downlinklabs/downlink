# 11. SyntheticTest source union

Date: 2026-12-10

## Status

Accepted. Amends [0008](0008-configmap-as-inline-test-source.md).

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

The schema lands before the fetchers. The operator sets a `SourceSupported` status condition on every SyntheticTest. For a source type it cannot yet fetch, the condition is `False` with reason `UnsupportedSourceType`, the operator deletes any CronWorkflow it owns for that test, and it schedules nothing. Each fetcher (#18 git, #19 bucket, #20 oci) adds its type to the operator's supported set.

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

   #16 decides how the revision is recorded on `SyntheticTestRun.status`.
3. **Finish with a clear outcome.** The source either succeeds (tests placed, revision reported) or fails with an error from a classified set (for example not found, unauthorized, unreachable), which #17 defines. A failed fetch MUST NOT start the test step, and it MUST be distinguishable from a test failure.

### Non-obligations

- A source does not validate that the content is a valid Playwright suite. That shows up as a test failure.
- A source does not cache between runs unless its own fetcher chooses to.

### Credentials

A source needing credentials uses, in order: the pod's ServiceAccount (workload identity), then a referenced Secret in the SyntheticTest's namespace. Credential values never appear in the SyntheticTest.

## Consequences

- Existing inline SyntheticTests keep working unchanged.
- A SyntheticTest with no source, or with an empty `inline`, is now rejected at admission. Such resources already failed to build a CronWorkflow before this change, so none of them were running.
- Unknown fields under `spec.source` are rejected for clients that use strict field validation (kubectl, Argo CD, Flux). Other clients have them silently pruned.
- Helm does not upgrade CRDs from `charts/downlink/crds`. Upgrading installs must apply the new CRD with `kubectl apply` before `helm upgrade`.
- Git, bucket and OCI SyntheticTests can be declared now but do not run until their fetchers ship. The `SourceSupported` condition makes that visible.

Related: #14 (epic), #15 (this schema), #16 (resolved revision), #17 (fetch failure classification), #18 (git), #19 (bucket), #20 (oci).
