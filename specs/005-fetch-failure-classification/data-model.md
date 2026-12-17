# Data Model: Fetch Failure Classification

## SyntheticTestRun.status (changed, additive)

| Field | Type | Change | Notes |
|-------|------|--------|-------|
| `phase` | string | New value `SourceFetchFailed` | Existing values unchanged: `Succeeded`, `Failed`, `Error`, `Running`. No CRD enum, so no schema change. |
| `message` | string | Sanitised for `SourceFetchFailed` | Same text as `fetchFailure.message`. Unchanged for other phases. |
| `source` | `*RunSource` | Unchanged shape | `revision` MUST be empty when `phase` is `SourceFetchFailed` (R5). |
| `fetchFailure` | `*FetchFailure` | **New, optional** | Present iff `phase == SourceFetchFailed`. |

### FetchFailure (new)

| Field | Type | Validation | Notes |
|-------|------|------------|-------|
| `reason` | `FetchFailureReason` | Required; enum `Unauthorized;NotFound;Timeout;Unreachable;InvalidBundle;UnsupportedMediaType;Unknown` | Stable; safe to use in alerts. |
| `message` | string | Optional; MaxLength 1024 | Sanitised (R7): no URL userinfo, query strings, or secret-like `key=value` pairs. |

### FetchFailureReason (new string type)

| Value | Typical cause |
|-------|---------------|
| `Unauthorized` | Credentials missing, expired or lacking permission (401/403, AccessDenied, auth required). |
| `NotFound` | Repository, ref, bucket, object or artifact does not exist. |
| `Timeout` | Fetch did not complete in time. |
| `Unreachable` | Endpoint cannot be reached: DNS failure, connection refused, no route. |
| `InvalidBundle` | Content fetched but is not a usable test bundle (corrupt archive, bad layout). |
| `UnsupportedMediaType` | Content's media type is not one the source accepts (OCI artifacts). |
| `Unknown` | The fetch failed but no recognised reason was reported or inferred. |

Any reported value outside the set is recorded as `Unknown`.

## SyntheticTest.status (unchanged shape)

`lastRunPhase` may now be `SourceFetchFailed`. No enum, no schema change.

## Phase transitions (terminal phase of a run)

```text
Workflow completes
   │
   ├── classifyFetchFailure ≠ nil ──► SourceFetchFailed  (fetchFailure set, revision empty,
   │                                                     fetch counter +1, no probe observation)
   │
   └── otherwise ──────────────────► Workflow phase as today (Succeeded / Failed / Error)
                                     (probe histogram observed as today)
```

`SourceFetchFailed` is terminal. A run never moves between `SourceFetchFailed` and another terminal phase.

## Workflow conventions (builder ↔ reconciler)

| Name | Kind | Owner | Meaning |
|------|------|-------|---------|
| `fetch-source` | Argo template name | `WorkflowBuilder` (fetchers that use a step) | A node of this template failing is a fetch failure (channel 2). |
| `run` | Argo template name | `WorkflowBuilder` | The test pod. Input-artifact failure here is a fetch failure (channel 3). Existing name. |
| `source-fetch-reason` | Argo output parameter | Fetch step | Reason from the fixed set (channel 1). |
| `source-fetch-message` | Argo output parameter | Fetch step | Optional human-readable message. |
| `downlinklabs.io/fetch-failure-observed` | Annotation on SyntheticTestRun | Run reconciler | Idempotency guard for the counter. |

## Metric

`synthetic_source_fetch_failures_total` (counter). Labels: `test_name`, `test_suite`, `environment`, `source_type`, `reason`. See [contracts/metrics.md](contracts/metrics.md).

## API view (SyntheticTestRunView, additive)

| Field | JSON | Notes |
|-------|------|-------|
| `FetchFailureReason` | `fetchFailureReason` (`string \| null`) | Null unless phase is `SourceFetchFailed`. |
| `FetchFailureMessage` | `fetchFailureMessage` (`string \| null`) | Null unless phase is `SourceFetchFailed`. |
