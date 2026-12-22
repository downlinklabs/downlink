# Data Model: Fetcher

**Feature**: [spec.md](spec.md) | **Research**: [research.md](research.md)

`SyntheticTest.spec` is unchanged (FR-020). This feature adds a `status.source` block, written only by the fetcher, and a `SourceReady` condition, written only by the operator. There is no new CRD (research R1).

## `SyntheticTest.status.source` (written only by the fetcher)

Present only for external-source tests. The fetcher patches this key alone (`{"status":{"source":…}}`) and never touches other status fields, the same way the run reconciler only patches the last-run fields today.

| Field | Type | Meaning |
|-------|------|---------|
| `observedGeneration` | int64 | SyntheticTest generation the fetcher last acted on. |
| `revision` | string | Revision currently offered (full commit SHA). Empty until the first success. |
| `sourceHash` | string | `ExternalSourceHash(spec.source)` of the declaration that produced `revision`. |
| `digest` | string | `sha256:<hex>` of the prepared archive for `revision`. |
| `url` | string | Signed download URL for `revision` (R6). The builder's input. |
| `history[]` | `{revision, digest, sourceHash, url, preparedTime}` | Current plus up to 2 previous entries, newest first (FR-006). `maxItems: 3`. |
| `lastError` | `{reason, message, time}` or absent | The last failed check or pull. Cleared by the next success. `reason` is `Unauthorized`, `NotFound`, `Unreachable`, `Timeout` or `Unknown`. `message` is sanitised and ≤ 1024 bytes. |

### Invariants (fetcher unit and envtest)

- **S1**: `revision`, `digest`, `url` and `sourceHash` always equal `history[0]`'s.
- **S2**: A failure only sets `lastError`. It never changes `revision` or `history`.
- **S3**: A success with a new revision prepends to `history`, trims it to 3, and clears `lastError`. A success with an unchanged revision clears `lastError` if it was set, and otherwise writes nothing.
- **S4**: The fetcher holds the blob of every `history` entry, or is re-preparing it after a restart.
- **S5**: The fetcher's patch contains only `status.source`. A unit test asserts the exact patch body.
- **S6**: When a test switches to inline, the fetcher removes `status.source` (patch to `null`) and its GC releases the blobs.

Check times are kept in memory and exposed as a metric, not written to status. That stops every test being patched every poll interval.

## `SyntheticTest.status.conditions[SourceReady]` (written only by the operator)

The operator derives it from `status.source` on every reconcile. The fetcher never writes conditions, so the `conditions` list keeps a single writer.

| `status.source` | `SourceReady` | Message |
|-----------------|---------------|---------|
| absent, or `sourceHash` ≠ current hash, and no `lastError` | `Unknown` / `Pending` | `waiting for the fetcher to prepare this source` |
| `lastError` set, and no revision for the current hash | `False` / `<lastError.reason>` | `<lastError.message>` |
| `lastError` set, and a revision for the current hash | `False` / `<lastError.reason>` | `<lastError.message>; still serving last good revision <12-char sha>` |
| revision for the current hash, no `lastError` | `True` / `Ready` | `revision <12-char sha> from ref <ref>` |

Inline tests get no `SourceReady`.

`lastError` is only shown against the current declaration when it is newer than the last spec change, meaning `observedGeneration` equals the test's generation. Otherwise the state is `Pending`.

## Schedulable rule (operator and trigger API, one shared function)

```text
schedulable(test) = SourceSupported == True
                    && status.source.revision != ""
                    && status.source.sourceHash == ExternalSourceHash(test.spec.source)
```

| State | `SourceReady` | CronWorkflow | Trigger API |
|-------|---------------|--------------|-------------|
| Waiting for first pull | `Unknown`/`Pending` | absent | 409 |
| Ready | `True` | present, pinned to `revision` | 202 |
| Failed pull, declaration unchanged, last good exists | `False`/`<Reason>` | present, pinned to last good | 202 |
| Failed pull, declaration changed or never ready | `False`/`<Reason>` | deleted | 409 |

`ExternalSourceHash` lives in `api/v1alpha1`: `sha256:` of the canonical JSON of the external source block. The operator and the fetcher use the same function.

## Workflow (built by `WorkflowBuilder` from the SyntheticTest, including `status.source`)

| Element | Value |
|---------|-------|
| `metadata.annotations[downlinklabs.io/source-type]` | `git` |
| `metadata.annotations[downlinklabs.io/source-revision]` | `status.source.revision` (declared) |
| `templates[run].inputs.artifacts[tests]` | `{path: /app/tests, http: {url: status.source.url}}` |
| ConfigMap volume | not emitted for external sources |

Full shape in [contracts/workflow-shape.md](contracts/workflow-shape.md).

## Fetcher internal state (not in the API)

| Item | Key | Lifetime |
|------|-----|----------|
| Resolver cache entry | source key `git\|<url>\|<ref>` | one poll interval |
| Last check / success time | `namespace/name` | process lifetime (metric only) |
| Bare repository cache | `hash(source key)` | while any test uses the key |
| Blob | `sha256:<digest>` | while any `status.source.history` entry references it |
| HMAC key | Secret `<fullname>-fetcher-signing` | until rotated |

## Run states (download failures only; pull failures never create runs)

```text
created (revision fixed) ──► download ──┬─ ok ──► runner ──┬─ exit 0 ─► Succeeded (revision)
                                        │                  └─ exit≠0 ─► Failed    (revision)
                                        └─ fail ─► SourceFetchFailed (Unreachable | NotFound | Unauthorized | Timeout | Unknown; revision "")
```

## If a dedicated resource is ever needed

`status.source` has the same shape a standalone source resource would carry in its status. If a second consumer appears (sources shared across tests as a first-class object, or the sync agent of ADR 0010), the block can move to its own CRD. The user-facing surface would stay the same: the `SourceReady` condition and `status.source.revision`.
