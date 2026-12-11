# Release notes: SyntheticTest source union (#15)

**Version change**: MINOR (new CRD fields, additive).

## What's new

- `spec.source` is now a union of `inline`, `git`, `bucket` and `oci`, and exactly one must be set. See [ADR 0011](../../decisions/0011-synthetictest-source-union.md).
- New status condition `SourceSupported` on every SyntheticTest.
- `git`, `bucket` and `oci` are **schema only** in this release. Such tests are accepted, but report `SourceSupported=False` (`UnsupportedSourceType`) and are not scheduled.

## Upgrade steps

Helm does not upgrade CRDs from `charts/downlink/crds`. Apply the new CRD before upgrading:

```sh
kubectl apply -f charts/downlink/crds/downlinklabs.io_synthetictests.yaml
helm upgrade downlink charts/downlink
```

## Behaviour changes

- A SyntheticTest with no `spec.source`, or with an empty `spec.source.inline`, is now rejected at admission. Such resources already failed to build a CronWorkflow, so none of them were running.
- Unknown fields under `spec.source` are rejected by clients that use strict field validation (kubectl, Argo CD, Flux).

## Fixes

- `make manifests` regenerates `operator/config/crd/bases` again. Before this release, controller-gen only honoured the last `output:crd:artifacts:config` flag, so only the chart copy was updated, and envtest ran against a stale CRD.
