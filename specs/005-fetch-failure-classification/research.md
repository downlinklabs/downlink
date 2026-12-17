# Research: Classify Fetch Failures Separately from Test Failures

## R1. Where a fetch happens, and how the operator recognises that it failed

**Decision**: One pure classifier, `classifyFetchFailure(*wfv1.Workflow) *FetchFailure`, in the run reconciler. It recognises a fetch failure through three channels, checked in this order. The first one that matches wins.

1. **Reported**: any node that emits the Argo output parameter `source-fetch-reason`. Its value is the reason; the optional `source-fetch-message` parameter is the message. Used by fetchers that run their own fetch step (OCI/ORAS, #20).
2. **Fetch step failed**: a node whose `templateName` is `fetch-source` ended `Failed` or `Error` without reporting a reason. Reason is inferred from the node message (R3), else `Unknown`.
3. **Input artifact failed**: the test pod node (template `run`) ended `Failed` or `Error` with a message that Argo produces when loading an input artifact fails. Reason is inferred from the message (R3). Used by fetchers that translate to Argo input artifacts on the test pod (git #18, bucket #19).

A run that matches none of these is not a fetch failure and keeps today's phase.

**Rationale**: The epic already commits to two fetch shapes. #18 and #19 load tests as Argo input artifacts on the test pod, so there is no separate step to watch, only Argo's error message. #20 will likely run a dedicated fetch step that can report its own reason. One classifier that understands both keeps FR-006 true: fetchers report or fail, and the reconciler needs no source-type-specific code. Channel 1 mirrors how `source-revision` is already reported (ADR 0011).

**Alternatives considered**:
- *Require every source to use a dedicated fetch step.* Uniform, but git and bucket would need an extra pod plus an artifact repository to hand tests to the test pod, which `artifactStorage` does not require today. Rejected as a constraint on #18/#19 this feature has no reason to impose.
- *Read the Pod's init-container status.* Exact, but pods may already be garbage collected (`podGC`) when the Workflow completes, and it adds an API call per run. Rejected.
- *A status condition on `Failed` instead of a phase.* Rejected in the spec (Assumptions).

## R2. Argo output parameters on failed steps

**Decision**: A fetch step reports its reason by writing it to a file declared as output parameter `source-fetch-reason` (and `source-fetch-message`), then exiting non-zero. If Argo does not record the parameter for a failed node, channel 2 still classifies the run as a fetch failure with reason `Unknown` or an inferred reason.

**Rationale**: Argo v3 saves output parameters for failed pods when the file exists. The fallback means a missing parameter can only lose the reason, never misclassify the run as a test failure. The quickstart verifies the behaviour against the Argo version in use (v3.7).

**Alternatives considered**: encode the reason in the exit code (fragile, collides with tool exit codes); encode it in the termination message (Argo already uses it for its own messages).

## R3. Inferring a reason from an Argo message

**Decision**: A pure function `reasonFromMessage(string) (FetchFailureReason, bool)` maps Argo node messages to reasons with an ordered, case-insensitive substring table. `bool` is false when the message does not look like a fetch error at all; channel 3 only fires when it is true. Starting table:

| Reason | Matches (examples) |
|--------|--------------------|
| `Timeout` | `deadline exceeded`, `i/o timeout`, `context deadline`, `timed out` |
| `Unreachable` | `no such host`, `connection refused`, `network is unreachable`, `dial tcp` |
| `Unauthorized` | `AccessDenied`, `403`, `401`, `authentication required`, `permission denied`, `InvalidAccessKeyId`, `SignatureDoesNotMatch` |
| `NotFound` | `NoSuchKey`, `NoSuchBucket`, `404`, `not found`, `repository not found`, `couldn't find remote ref` |
| `InvalidBundle` | `gzip: invalid header`, `tar:`, `unexpected EOF` (during extract) |
| `UnsupportedMediaType` | `unsupported media type` |

Channel 3 additionally requires the message to carry Argo's artifact-loading marker (for example `failed to load artifacts` / `artifact`). The exact markers and messages are captured from a real Argo v3.7 cluster (quickstart step 5) into `operator/internal/controller/testdata/argo-messages.yaml` and the table is unit-tested against those fixtures. #18 and #19 add their own captured fixtures and table rows; the table is data, so adding rows changes no control flow (Open/Closed).

**Rationale**: Argo surfaces artifact errors only as text. Pinning the table to captured fixtures keeps it honest. `Unknown` is always safe.

**Known limit**: if the whole Workflow hits its deadline while an input artifact is still downloading, Argo's message is the generic pod-deadline text with no artifact marker, which is identical to a test that ran too long. Channel 3 cannot tell them apart without reading the Pod, so that case stays `Failed`. A deadline hit inside a `fetch-source` step (channel 2) is classified `Timeout`. Artifact downloads that time out on their own (`i/o timeout`) carry the marker and are classified `Timeout`.

**Alternatives considered**: regexes per provider (harder to read, no gain); passing Argo messages through raw (#19 explicitly rejects this).

## R4. Phase value and where the reason lives

**Decision**: `status.phase: SourceFetchFailed` plus a new optional `status.fetchFailure: {reason, message}`. `status.message` is set to the same sanitised message so consumers that only read `message` still see something useful and secret-free. `SyntheticTest.status.lastRunPhase` copies the phase as today.

**Rationale**: `phase` has no enum in the CRD, so a new value is additive. A structured `fetchFailure` gives tools and docs a stable place to read the reason without parsing text.

## R5. Revision on a fetch-failed run

**Decision**: When `classifyFetchFailure` returns non-nil, `status.source.revision` is left empty, regardless of channels in `resolveRevision`.

**Rationale**: Feature 004 records a declared revision whenever a test pod node exists. With input artifacts (channel 3), the test pod node exists even though content was never placed, and #18 plans a declared SHA. Without this rule a fetch-failed git run would record a revision it never ran, breaking 004 G3.

## R6. Metrics

**Decision**:
- New counter `synthetic_source_fetch_failures_total`, labels `test_name`, `test_suite`, `environment`, `source_type`, `reason`. Registered in `internal/monitoring` next to the probe histogram and injected into the run reconciler as a `prometheus.CounterVec`-backed interface.
- Increment once per `SourceFetchFailed` run, guarded by the annotation `downlinklabs.io/fetch-failure-observed`, exactly like `probe-metric-observed`.
- `synthetic_test_duration_seconds` is not observed for `SourceFetchFailed` runs.

**Rationale**: Matches the issue (source type and reason) and the existing probe label set so one test can be joined across both metrics. Cardinality is tests × 7 reasons, bounded. Naming follows the existing `synthetic_` prefix.

**Alternatives considered**: a `status="fetch_failed"` value on the probe histogram (would recreate the problem for any alert written as `status!="passed"`, and a duration is meaningless for a fetch failure).

## R7. Message sanitisation

**Decision**: A pure `sanitiseFetchMessage(string) string`: remove URL userinfo (`https://user:token@host` → `https://host`), drop URL query strings and fragments (signed URLs), redact `key=value` pairs whose key contains `token`, `secret`, `password`, `signature` or `credential`, collapse whitespace, truncate to 1024 bytes on a rune boundary with a trailing `…`.

**Rationale**: FR-005. Argo messages can echo full artifact URLs, and presigned URLs carry credentials in the query string.

## R8. Inline

**Decision**: Inline never produces `SourceFetchFailed`. Its template has no `fetch-source` step and no input artifacts, so none of R1's channels can match.

**Rationale**: Inline content is mounted from an operator-owned ConfigMap, not fetched. Spec edge case updated accordingly.

## R9. Documentation and alerting guidance

**Decision**: New docs page `packages/docs/src/content/docs/guides/fetch-failures.md` covering the phase, each reason with typical causes, the metric, and example PromQL alert rules: a Developer-facing test failure alert on `synthetic_test_duration_seconds_count{status="failed"}` (unaffected by fetch failures), and an operator-facing, non-paging fetch-failure alert on `increase(synthetic_source_fetch_failures_total[15m]) > 0` grouped by `source_type, reason`. ADR 0011 obligation 3 is amended with the reason set and the reporting channels. `CONTEXT.md` gains **Fetch Failure** and **Fetch Failure Reason**. Release notes call out the new phase value.
