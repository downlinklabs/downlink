# Data Model: Record Resolved Source Revision on SyntheticTestRun

## SyntheticTestRun (`downlinklabs.io/v1alpha1`) — additive change

`status` gains one optional field. No existing field changes (FR-010).

| Field | Type | Required | Notes |
|-------|------|----------|-------|
| `status.source` | `RunSource` | No | Absent on runs created before this feature (FR-008). Set on every run reconciled after it (FR-001). |

### RunSource

| Field | Type | Required | Validation | Notes |
|-------|------|----------|------------|-------|
| `type` | `SourceType` (`inline` \| `git` \| `bucket` \| `oci`) | Yes (when `source` is set) | enum | Reuses the existing `SourceType` from `synthetictest_source.go`. |
| `revision` | string | No | `maxLength: 512` | Empty only when the run ended before content was placed (FR-003). Never a branch or tag name. |

Revision format by type (from ADR 0011):

| Type | Format | Example |
|------|--------|---------|
| `inline` | `sha256:<64 lowercase hex>` of the exact inline string | `sha256:9f86d081884c7d65…` |
| `git` | 40-character commit SHA (#18) | `3f2a…` |
| `bucket` | object version / ETag, or `sha256:<hex>` manifest hash for a prefix (#19) | `"0x8DC…"` |
| `oci` | manifest digest (#20) | `sha256:…` |

## Workflow annotations (operator-internal, written by `WorkflowBuilder`)

| Key | Value | Set on |
|-----|-------|--------|
| `downlinklabs.io/source-type` | the `SourceType` | `CronWorkflow.spec.workflowMetadata.annotations` and `Workflow.metadata.annotations` |
| `downlinklabs.io/source-revision` | the declared revision, when known from the spec | same |

## Workflow output parameter (fetcher-reported)

| Name | Producer | Meaning |
|------|----------|---------|
| `source-revision` | a fetch step (future #18–#20) | The resolved revision. Overrides the declared annotation when present and non-empty. |

## Inline-source ConfigMap — replaces `<test>-config`

| Attribute | Value |
|-----------|-------|
| Name | `<test>-source-<first 10 hex of sha256(inline)>` |
| `immutable` | `true` |
| Data key | `test.spec.ts` (unchanged) |
| Labels | `downlinklabs.io/synthetic-test: <test>` |
| Annotations | `downlinklabs.io/source-generation: <SyntheticTest metadata.generation when created>` |
| Owner | the SyntheticTest |
| Retention | Current, plus the two previous ones with the highest `source-generation`. Older ones are deleted on reconcile. Generation is used instead of creation timestamp because the timestamp has one-second resolution and ties on rapid edits. The legacy `<test>-config` is deleted after migration if the SyntheticTest owns it. |

## API view: `SyntheticTestRunView` — additive

| JSON field | Type | Notes |
|------------|------|-------|
| `sourceType` | string \| null | null when the run has no `status.source` |
| `sourceRevision` | string \| null | null when the type is unknown or the revision is empty |

## Resolution rules (pure function of a completed Workflow)

```
type     = annotations["downlinklabs.io/source-type"]           (empty → no status.source)
reported = first non-empty node output parameter "source-revision"
declared = annotations["downlinklabs.io/source-revision"]
revision = reported  if reported != ""
         = declared  if declared != "" and workflow has ≥1 Pod node
         = ""        otherwise
```

## State

`status.source` is written once, on the same status update that records the terminal phase. A re-reconcile of the same completed Workflow produces the same value, so the write is idempotent.
