# Contract: reporting a fetch failure (for fetcher implementers, #18–#20)

A source type gets fetch-failure classification without touching the run reconciler by following one of these shapes. This is added to ADR 0011, obligation 3.

## Shape A: dedicated fetch step

Use when the fetch runs in its own Argo step before the test pod (expected for OCI, #20).

- The step's template MUST be named `fetch-source`.
- On success it emits `source-revision` (unchanged from 004) and MUST NOT emit `source-fetch-reason`.
- On failure it SHOULD write:
  - `source-fetch-reason`: one of `Unauthorized`, `NotFound`, `Timeout`, `Unreachable`, `InvalidBundle`, `UnsupportedMediaType`, `Unknown`;
  - `source-fetch-message` (optional): a short human-readable description,

  as Argo output parameters (`valueFrom.path`), then exit non-zero.
- If it fails without writing a reason, the run is still `SourceFetchFailed`; the reason is inferred from the node message or set to `Unknown`.
- The test step MUST depend on `fetch-source` succeeding.

## Shape B: Argo input artifact on the test pod

Use when tests are loaded as an Argo input artifact on the `run` template (git #18, bucket #19).

- Nothing to emit. When the `run` template declares input artifacts and its node fails in Argo's `init` container (message prefix `init:`), the run is a fetch failure. The reason is mapped from the message, or `Unknown`.
- The `run` template must be inline in the Workflow spec (as `WorkflowBuilder` produces it), not referenced through a WorkflowTemplate.
- The fetcher's PR MUST add captured Argo messages for its provider's common failures to `operator/internal/controller/testdata/argo-messages.yaml` (one `name`/`reason`/`message` entry each) and any missing rows to the reason table, with tests proving each maps to the right reason.
- A declared `source-revision` annotation is ignored when the run is classified as a fetch failure.

## Precedence

1. A reported `source-fetch-reason` on any node.
2. A failed `fetch-source` node.
3. A failed `run` node whose message is an input-artifact error.

Otherwise the run is not a fetch failure.

## Reason values

An unrecognised reported value is recorded as `Unknown`. Fetchers must not invent new values; adding one is a change to this contract and the CRD enum.
