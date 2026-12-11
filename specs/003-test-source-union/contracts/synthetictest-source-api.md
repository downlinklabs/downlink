# Contract: `SyntheticTest.spec.source` API

The user-facing API contract for `downlinklabs.io/v1alpha1` SyntheticTest. Field definitions are in [data-model.md](../data-model.md).

## Accepted forms

```yaml
# inline (unchanged from today)
spec:
  source:
    inline: |
      import { test } from "@playwright/test";
      test("home", async ({ page }) => { await page.goto("https://example.com"); });
---
# git
spec:
  source:
    git:
      url: https://github.com/acme/synthetics.git
      ref: main            # optional, defaults to main
      path: checkout/      # optional, defaults to repository root
      secretRef:           # optional, for private repositories
        name: synthetics-git
---
# bucket: workload identity (preferred)
spec:
  source:
    bucket:
      provider: s3         # s3 | gcs | azure
      url: s3://acme-synthetics/checkout/
      serviceAccountName: synthetics-reader
---
# bucket: Secret fallback
spec:
  source:
    bucket:
      provider: gcs
      url: gs://acme-synthetics/checkout/
      secretRef:
        name: synthetics-gcs
---
# oci
spec:
  source:
    oci:
      ref: ghcr.io/acme/checkout-tests:v1.4.2
      pullSecrets:
        - name: ghcr-pull
```

## Rejections at admission

| Input | Error message contains |
|-------|------------------------|
| `source: {}` | `exactly one of inline, git, bucket, oci must be set` |
| `source` omitted | `spec.source: Required value` |
| `inline` and `git` both set | `exactly one of inline, git, bucket, oci must be set` |
| `inline: ""` | `spec.source.inline` … `at least 1 chars long` |
| `git: {}` | `spec.source.git.url: Required value` |
| `bucket.provider: minio` | `spec.source.bucket.provider: Unsupported value` … `"s3", "gcs", "azure"` |
| `bucket` with `serviceAccountName` and `secretRef` | `set at most one of serviceAccountName, secretRef` |
| `oci: {}` | `spec.source.oci.ref: Required value` |
| `git.refs: main` (unknown field, strict validation) | `unknown field "spec.source.git.refs"` |

## Status surface

| Source type (this release) | `status.conditions[type=SourceSupported]` | CronWorkflow |
|-----------------------------|--------------------------------------------|--------------|
| `inline` | `True` / `Supported` | Created or updated |
| `git`, `bucket`, `oci` | `False` / `UnsupportedSourceType` | Not created; deleted if present |

## Compatibility guarantees

- Any manifest accepted before this change that has a non-empty `source.inline` is accepted after it and reconciles to an identical CronWorkflow and ConfigMap.
- The fields are not exposed as Argo artifact fields. The operator translates each source type internally, and that translation may change without an API change.
