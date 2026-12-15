# 8. ConfigMap as inline test source

Date: 2026-10-21

## Status

Accepted. Amended by [0011](0011-synthetictest-source-union.md): the reserved `source.s3` is superseded by `source.bucket` with `provider: s3`. Amended 2026-12-14 (#16): inline content is rendered into immutable, content-addressed ConfigMaps (see below).

## Context

The runner image contains the Playwright runtime (browsers, node_modules) but no test files — test code must be injected
at pod startup. Options considered: bake tests into the image (requires rebuild on every test change), S3 download via init
container (good for CI-published suites, adds init container complexity), or inline in the CR stored as a ConfigMap volume.

## Decision

For the current milestone, test source is embedded in `SyntheticTest.Spec.Source.Inline` as a string. The operator creates
a `<test-name>-config` ConfigMap from this field and mounts it at `/app/tests` in the runner pod. This is the only supported
source mode today.

S3-based source (a key pointing to a versioned test bundle downloaded by an init container) is specified in the product plan
as a future option but is not yet implemented.

### Amendment 2026-12-14: content-addressed ConfigMaps

Each run records the revision of the test code it executed (ADR 0011). For inline sources, that revision is the SHA-256 of `spec.source.inline`, declared on the Workflow when it is built. A single mutable `<test-name>-config` ConfigMap could not guarantee that the mounted bytes matched that declaration. An edit landing between Workflow submission and pod start would mount the new content, and the kubelet's ConfigMap cache can serve stale content to a new pod.

The operator therefore renders each inline source into an immutable ConfigMap named `<test-name>-source-<first 10 hex of sha256>`. It is labelled `downlinklabs.io/synthetic-test`, annotated with the SyntheticTest generation that created it (`downlinklabs.io/source-generation`), and owned by the SyntheticTest. The Workflow mounts that exact name, so the mounted content and the declared revision match by construction.

The current ConfigMap and the two previous ones with the highest generation are kept, so runs submitted just before an edit can still start. Older ones are deleted on reconcile. The legacy `<test-name>-config` is deleted once the SyntheticTest owns a content-addressed one.

## Consequences

- Getting started requires only a `kubectl apply`; no CI pipeline or S3 bucket is needed.
- Test source is stored in etcd as part of the CR; large test suites will hit etcd value size limits (~1 MB).
- Updating a test means editing the CR, which naturally goes through GitOps review.
- The S3 path is already reserved in the spec (`source.s3`) so migrating to it won't break the API.
