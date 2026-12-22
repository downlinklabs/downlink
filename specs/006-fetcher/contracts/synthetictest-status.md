# Contract: SyntheticTest source status and scheduling

## Status shape (additive)

```yaml
status:
  source:                       # written only by downlink-fetcher
    observedGeneration: 4
    revision: 3f2a9c1d5e8b7a6f4c3d2e1f0a9b8c7d6e5f4a3b
    sourceHash: sha256:9c1e…
    digest: sha256:77ab…
    url: http://downlink-fetcher.downlink.svc:8080/v1/artifacts/team-a/checkout-probe/3f2a9c1d….tar.gz?token=Qm9…
    history:
      - { revision: 3f2a9c1d…, digest: sha256:77ab…, sourceHash: sha256:9c1e…, url: "…", preparedTime: "2026-12-20T10:01:12Z" }
      - { revision: 8d0e4b2a…, digest: sha256:41f0…, sourceHash: sha256:9c1e…, url: "…", preparedTime: "2026-12-20T09:12:40Z" }
    lastError:
      reason: NotFound
      message: "couldn't find remote ref mian in https://github.com/acme/tests.git"
      time: "2026-12-20T10:06:00Z"
  conditions:                   # written only by the operator
    - type: SourceSupported     # 003, unchanged
    - type: SourceReady         # new, external sources only
      status: "False"
      reason: NotFound
      message: "couldn't find remote ref mian in https://github.com/acme/tests.git; still serving last good revision 3f2a9c1d5e8b"
```

Printer column added: `Source` (`.status.conditions[?(@.type=="SourceReady")].reason`).

## Write ownership

| Field | Writer | How |
|-------|--------|-----|
| `status.source` | fetcher | `Status().Patch` with a merge patch containing only `{"status":{"source":…}}`, built by one helper |
| `status.conditions` (incl. `SourceReady`) | operator (SyntheticTest reconciler) | existing `MergeFrom` status patch |
| last-run fields | operator (run reconciler) | existing, unchanged |

## Operator reconciler cases (envtest)

| ID | Given | Then |
|----|-------|------|
| R1 | git test, fetcher enabled, no `status.source` | `SourceReady=Unknown/Pending`, no CronWorkflow, no inline ConfigMap |
| R2 | `status.source` with a revision for the current hash, no `lastError` | `SourceReady=True`, CronWorkflow pinned to the revision |
| R3 | `status.source.revision` changes | CronWorkflow annotation and URL updated, nothing else changes |
| R4 | `lastError` set, revision for the current hash | `SourceReady=False/<reason>` with the "still serving" message, CronWorkflow kept on the last good revision |
| R5 | `spec.source.git.ref` edited; `status.source.sourceHash` is the old hash | CronWorkflow **deleted**, `SourceReady=Unknown/Pending` (or `False` once `lastError` arrives for the new generation) |
| R6 | R5, then `status.source` arrives with the new hash | CronWorkflow recreated on the new revision |
| R7 | git test, fetcher **disabled** | `SourceSupported=False/UnsupportedSourceType` ("fetcher is not enabled"), no `SourceReady`, no CronWorkflow |
| R8 | Test switched git → inline | `SourceReady` removed, inline ConfigMap and CronWorkflow as today. The operator ignores any leftover `status.source`, which the fetcher removes (S6). |
| R9 | Test switched inline → git | inline ConfigMaps pruned, R1 path |
| R10 | Inline test | no `SourceReady`, output identical to before |

The reconciler already reconciles on every SyntheticTest change, including status (`For(&SyntheticTest{})` with no predicate), so the fetcher's patches requeue it with no new watch.

## Fetcher reconciler cases (envtest, fake puller)

| ID | Given | Then |
|----|-------|------|
| P1 | New git test | Resolves and prepares, then patches `status.source` with revision, hash, url and a single history entry |
| P2 | Same revision at the next poll | No patch (S3) |
| P3 | New commit | Prepends to history (≤ 3), url updated |
| P4 | Pull fails, last good exists | Only `lastError` patched (S2) |
| P5 | Inline test | Ignored. If `status.source` is present, it is removed (S6). |
| P6 | Patch body | Contains only `status.source` (S5) |
| P7 | `ssh://` URL or `secretRef` set (before 007) | `lastError{Unknown, "SSH sources require …"}`, nothing prepared |

## Trigger API

| Given | `POST /api/v1/tests/{ns}/{name}/trigger` |
|-------|------------------------------------------|
| Schedulable git test | `202` (as today), Workflow built from `status.source` (W1–W3) |
| Not schedulable | `409 Conflict`, `{"error":"source not ready: <SourceReady message>","code":"source_not_ready"}`. The handler checks the shared schedulable rule, and the builder's `ErrSourceNotReady` maps to the same response as a fallback. |
| Inline test | unchanged |
