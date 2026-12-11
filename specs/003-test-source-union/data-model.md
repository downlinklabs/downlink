# Data Model: Test Source Union on SyntheticTest

**Feature**: [spec.md](./spec.md) | **Research**: [research.md](./research.md)

All changes are additive to `downlinklabs.io/v1alpha1`, in `operator/api/v1alpha1/synthetictest_types.go`.

## SyntheticTestSpec (changed)

| Field | Change |
|-------|--------|
| `source` | Becomes **required**. Type stays `SyntheticTestSource`. |

## SyntheticTestSource (changed): union

Exactly one member must be set. CEL rule: `[has(self.inline), has(self.git), has(self.bucket), has(self.oci)].exists_one(x, x)`, with the message `exactly one of inline, git, bucket, oci must be set`.

| Field | Type | Required | Notes |
|-------|------|----------|-------|
| `inline` | string | union member | **Unchanged type.** New: MinLength=1. |
| `git` | `*GitSource` | union member | New |
| `bucket` | `*BucketSource` | union member | New |
| `oci` | `*OCISource` | union member | New |

## GitSource (new)

| Field | Type | Required | Default | Validation |
|-------|------|----------|---------|------------|
| `url` | string | yes | — | MinLength=1. Accepts https and SSH forms. |
| `ref` | string | no | `main` | Branch, tag or commit SHA. Resolved by #16/#18. |
| `path` | string | no | `""` (repository root) | File or directory inside the repository. |
| `secretRef` | `*corev1.LocalObjectReference` | no | — | Same namespace. Existence not checked at admission. |

## BucketSource (new)

| Field | Type | Required | Validation |
|-------|------|----------|------------|
| `provider` | string | yes | Enum: `s3`, `gcs`, `azure` |
| `url` | string | yes | MinLength=1. Per-provider format is checked by the #19 fetcher. |
| `serviceAccountName` | string | no | Workload identity path (preferred). |
| `secretRef` | `*corev1.LocalObjectReference` | no | Fallback path. |

CEL rule on the type: `!(has(self.serviceAccountName) && has(self.secretRef))`, with the message `set at most one of serviceAccountName, secretRef`.

## OCISource (new)

| Field | Type | Required | Validation |
|-------|------|----------|------------|
| `ref` | string | yes | MinLength=1. Pinning to a tag or digest is recommended. |
| `pullSecrets` | `[]corev1.LocalObjectReference` | no | `listType=atomic` |

## SourceType (new, Go-only)

`SyntheticTestSource.Type() SourceType` returns one of `Inline`, `Git`, `Bucket`, `OCI`, or `""` when no member is set. It is a pure method with no API calls. The reconciler uses it to decide whether the source is supported, and #16 and #17 reuse it.

## SyntheticTestStatus (changed)

| Field | Type | Change |
|-------|------|--------|
| `lastRunPhase` | string | Unchanged |
| `lastRunAt` | `*metav1.Time` | Unchanged |
| `conditions` | `[]metav1.Condition` | **New.** `listType=map`, `listMapKey=type` |

### Condition `SourceSupported`

| Status | Reason | When |
|--------|--------|------|
| `True` | `Supported` | Source type is `inline` (later: any type with a shipped fetcher). |
| `False` | `UnsupportedSourceType` | Source type is valid in the schema but this operator version cannot fetch it. The message names the type. |

### State transitions

```
            apply inline                         edit to git/bucket/oci
 (new) ───────────────────▶ SourceSupported=True ─────────────────────▶ SourceSupported=False
   │                         CronWorkflow present ◀──────────────────── CronWorkflow deleted
   │                                               edit back to inline
   └── apply git/bucket/oci ───────────────────────────────────────────▶ SourceSupported=False
                                                                          no CronWorkflow
```

The `<name>-config` ConfigMap from an earlier inline source is left in place when a test switches away from inline. It has an owner reference, so it is removed with the SyntheticTest. Nothing mounts it while no CronWorkflow exists.
