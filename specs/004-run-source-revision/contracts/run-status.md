# Contract: `SyntheticTestRun.status.source`

## Shape

```yaml
apiVersion: downlinklabs.io/v1alpha1
kind: SyntheticTestRun
status:
  phase: Failed
  finishedAt: "2026-12-14T10:02:11Z"
  source:
    type: inline
    revision: sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08
```

## Guarantees

| # | Guarantee |
|---|-----------|
| G1 | Every SyntheticTestRun reconciled after upgrade has `status.source.type`. |
| G2 | `status.source.revision` is set for succeeded and failed runs whose content was placed. |
| G3 | `status.source.revision` is empty (field omitted) when the run ended before content was placed. A guessed or "current" value is never recorded. |
| G4 | The revision is the one the run executed. Editing or deleting the SyntheticTest mid-run does not change it. |
| G5 | Two runs with equal `(type, revision)` executed byte-identical test content. |
| G6 | SyntheticTestRuns without `status.source` (created before upgrade) remain valid and are never backfilled. |
| G7 | `revision` is never a mutable name (branch, tag, `latest`). |

## Reporting a revision (for fetcher implementers, #18–#20)

A source type reports its revision by **either**:

- **Declaring** it at build time: `WorkflowBuilder` sets the Workflow annotation `downlinklabs.io/source-revision`. Only use this when the spec alone pins the content immutably.
- **Reporting** it at fetch time: the fetch step emits an Argo output parameter named `source-revision`. This takes precedence over a declared value.

A fetch step that fails MUST NOT emit `source-revision`. Nothing else is required. The run reconciler records the revision without source-type-specific code.
