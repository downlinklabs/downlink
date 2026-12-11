# Research: Test Source Union on SyntheticTest

**Feature**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md)

Each entry resolves an open question from the Technical Context.

## R1. Keep `inline` as a string or move it to an object

- **Decision**: Keep `spec.source.inline` as a string. Add `git`, `bucket`, and `oci` as new optional pointer fields next to it on `SyntheticTestSource`.
- **Rationale**: `inline` is already a string in `operator/api/v1alpha1/synthetictest_types.go:25`, and ADR 0008 relies on that. Changing its type is a breaking change under the constitution's Open/Closed principle and needs a MAJOR version. Keeping it means existing manifests are compatible by construction, which covers FR-003 and SC-001 with nothing to convert.
- **Alternatives considered**:
  - `inline: {content: string}` plus a conversion webhook. Rejected because it adds a webhook, certificates and a second stored version, just to wrap one string.
  - A new `inlineFiles` object with the string kept as a deprecated alias. Deferred. It is additive and can come later if multi-file inline tests are wanted.

## R2. How to enforce "exactly one source type"

- **Decision**: Add a CEL rule to the `SyntheticTestSource` type with `+kubebuilder:validation:XValidation`:
  `rule="[has(self.inline), has(self.git), has(self.bucket), has(self.oci)].exists_one(x, x)"`, with the message `"exactly one of inline, git, bucket, oci must be set"`.
  Mark `spec.source` as required so a missing source block is rejected too (CEL rules on a type don't run when the field is absent).
  Add `+kubebuilder:validation:MinLength=1` to `inline`. Without it, `inline: ""` counts as set for `has()` while carrying no tests.
- **Rationale**: The issue asks for CEL. It runs in the API server, so it needs no webhook. It works the same for `kubectl`, GitOps controllers and the operator's own client, and envtest's API server enforces it, so it can be tested first (Principle III). Its cost is fixed, because the rule only checks for presence over four fields.
- **Alternatives considered**: A validating webhook. Rejected for the same infrastructure cost as R1. OpenAPI `oneOf`. Rejected because structural schemas restrict `oneOf`, and its error messages are unhelpful.
- **Compatibility note**: An object stored before the upgrade that would fail the new rule (a SyntheticTest with no source, or with an empty inline) already failed in `BuildCronWorkflow` (`operator/pkg/builder/workflow_builder.go:42`), so it never ran. CRD validation ratcheting, which is GA in Kubernetes 1.33 (the envtest version here, from `k8s.io/api v0.33.1`) and on by default since 1.30, lets updates that don't touch those fields go through.

## R3. Field-level validation inside each source type

- **Decision**:
  - `git.url`: required, MinLength=1, with no pattern so that https and SSH (`git@host:org/repo`) URLs both work. `git.ref`: optional, `+kubebuilder:default=main`. `git.path`: optional, where empty means the repository root.
  - `bucket.provider`: required, `+kubebuilder:validation:Enum=s3;gcs;azure`. `bucket.url`: required, MinLength=1.
  - `bucket` credentials: CEL rule `!(has(self.serviceAccountName) && has(self.secretRef))`, with the message `"set at most one of serviceAccountName, secretRef"`.
  - `oci.ref`: required, MinLength=1. `oci.pullSecrets`: optional list.
- **Rationale**: Required, enum and default markers give errors that name the field (FR-009, SC-003). Checking URL syntax per provider is left to the fetchers (#18–#20), so this schema doesn't reject valid forms it hasn't anticipated. Allowing only one credential path on a bucket makes "workload identity first, Secret as fallback" an explicit choice instead of a silent priority rule.
- **Alternatives considered**: A CEL rule tying the URL scheme to the provider (for example `s3://` for `s3`). Deferred to #19, where the fetcher defines which forms it accepts.

## R4. Rejecting unknown fields (FR-008)

- **Decision**: Use the API server's strict field validation. Do not add `x-kubernetes-preserve-unknown-fields`. Document that `kubectl` (which defaults to `--validate=strict` since 1.27), Argo CD and Flux server-side apply reject unknown fields, and that clients which don't request strict validation have unknown fields pruned.
- **Rationale**: Structural CRD schemas already prune unknown fields, and strict field validation turns that pruning into a rejection for clients that ask for it, which covers the GitOps and kubectl paths from FR-008. Doing better for every client would need a webhook (rejected in R2).
- **Alternatives considered**: Catch-all CEL rules such as `self.all(k, k in [...])` on each object. Rejected because pruning removes unknown keys before CEL runs, so those rules never see them.

## R5. Credential references

- **Decision**: Use `corev1.LocalObjectReference` for `git.secretRef`, `bucket.secretRef` and each `oci.pullSecrets` entry. Make `bucket.serviceAccountName` a plain string.
- **Rationale**: These are the same types Kubernetes uses for `imagePullSecrets`, so they're familiar and limited to the namespace by construction (FR-007). No field takes a secret value. Argo `Template` has a per-template `serviceAccountName` (argo-workflows v3.7.14, `workflow_types.go:743`), so #19 can run a bucket fetch step under a different ServiceAccount from the test step. The field is therefore implementable and not just aspirational.
- **Alternatives considered**: A `secretKeyRef` with a key name. Rejected because each fetcher defines which keys it expects, which keeps users from hard-coding key names in the CR.

## R6. Behaviour for source types the operator cannot yet run (FR-011)

- **Decision**:
  - Add `Conditions []metav1.Condition` to `SyntheticTestStatus` (additive).
  - At the start of each reconcile, the reconciler calls a pure helper that classifies the source. For anything other than `inline` it:
    1. sets condition `SourceSupported=False` with reason `UnsupportedSourceType` and a message naming the type,
    2. deletes any existing CronWorkflow it owns for this test,
    3. skips the ConfigMap and CronWorkflow steps.
  - For `inline` it sets `SourceSupported=True`, reason `Supported`.
  - The status is written with a status-subresource merge patch.
- **Rationale**: This makes "accepted but inert" visible in `kubectl get -o yaml`, removes any schedule left over when a test switches source type (FR-012), and keeps `WorkflowBuilder` free of API calls (Single Responsibility). The set of supported types sits in one helper, so #18–#20 each widen it by one line (Open/Closed).
- **Alternatives considered**:
  - Rejecting non-inline types at admission until their fetchers ship. Rejected because it would mean a CRD change for each child issue, and the spec asks for the schema to land first.
  - Only logging. Rejected because users can't see operator logs (SC-005).

## R7. Where the source contract is documented (FR-013, FR-014)

- **Decision**: Add ADR `decisions/0011-synthetictest-source-union.md`. It records the union decision and contains the normative source contract (see [contracts/source-contract.md](./contracts/source-contract.md)). Then:
  - Update `CONTEXT.md` so "S3 Source (planned)" becomes Git, Bucket and OCI Source entries.
  - Add a status note to ADR 0008 saying `source.s3` is superseded by `bucket`.
  - Add one sample manifest per source type under `operator/config/samples/`.
  - Add a README section showing the four forms and the credential order.
- **Rationale**: ADRs are where this repo records cross-cutting decisions, and the child issues will link to them.
- **Test directory naming**: The contract describes the destination as "the runner's test directory" (today `/app/tests`, per ADR 0008), not the literal `/tests` from the issue. This avoids changing the runner's mount path in this feature.

## R8. CRD delivery and Helm

- **Decision**: Regenerate CRDs with `make manifests`, which writes both `operator/config/crd/bases` and `charts/downlink/crds` (`operator/Makefile:97`). Add a release note that Helm does not upgrade CRDs from `crds/`, so users upgrading with Helm must `kubectl apply` the new CRD.
- **Rationale**: This is the existing delivery path, and the Helm behaviour is a known limitation of `crds/`. The new fields are inert until the CRD is applied: an old CRD prunes `git`, `bucket` and `oci`, and inline keeps working either way.
