# Feature Specification: Test Source Union on SyntheticTest

**Feature Branch**: `003-test-source-union`

**Created**: 2026-12-10

**Status**: Draft

**Input**: User description: "gh issue 15 — Define spec.source union on SyntheticTest (part of epic #14: external test sources for SyntheticTest)"

## Context

Today a SyntheticTest can only carry its Playwright test code inline in the resource, which caps suites at a single file of roughly 1 MB and forces teams to copy tests out of the repositories, buckets, and registries where they already live. Epic #14 lets teams point Downlink at storage they already own. This feature is the first step of that epic: it defines the **shape of the API** that names where a test's code comes from. It does not implement fetching from git, object storage, or OCI registries; those land in #18, #19, and #20.

The source field is Downlink's own schema. Whatever mechanism later fetches a given source type is an implementation detail hidden behind it.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Existing inline tests keep working (Priority: P1)

A Developer has SyntheticTests in production that embed their test code inline. After the operator is upgraded to the version that introduces the source union, those resources keep validating, reconciling, and running exactly as before, with no edits to their manifests.

**Why this priority**: Breaking every existing SyntheticTest on upgrade would be the worst possible outcome of this change. Backwards compatibility is the gate for shipping anything else.

**Independent Test**: Apply a SyntheticTest manifest that was valid before the change to a cluster running the new operator, and confirm it is accepted, produces the same scheduled workflow and mounted test file as before, and runs to the same result.

**Acceptance Scenarios**:

1. **Given** a SyntheticTest created before the upgrade with inline test code, **When** the operator is upgraded, **Then** the resource stays valid, keeps its schedule, and its next run executes the same test code.
2. **Given** a manifest in the pre-upgrade inline format stored in a GitOps repository, **When** it is re-applied after the upgrade, **Then** it is accepted without warnings that would block a GitOps sync and without any diff the sync tool would treat as drift.
3. **Given** an existing inline SyntheticTest, **When** a Developer reads it back from the cluster, **Then** the stored source is unchanged from what was applied.

---

### User Story 2 - Declare where test code lives (Priority: P1)

A Developer writing a new SyntheticTest declares exactly one source for its test code: inline content, a git repository, an object storage bucket, or an OCI artifact. Each source type exposes only the fields that make sense for it (for example, a git source has a repository URL, a ref, and a path; an OCI source has an artifact reference and pull secrets).

**Why this priority**: This is the API the rest of the epic builds on. Git, bucket, and OCI fetching cannot be implemented until there is an agreed, validated place to declare them.

**Independent Test**: Apply one SyntheticTest manifest per source type with valid fields, and confirm each is accepted and stored with its fields intact.

**Acceptance Scenarios**:

1. **Given** a manifest declaring a git source with a repository URL, ref, and path, **When** it is applied, **Then** it is accepted and the fields read back unchanged.
2. **Given** a manifest declaring a bucket source with a provider of s3, gcs, or azure and a URL, **When** it is applied, **Then** it is accepted.
3. **Given** a manifest declaring an OCI source with an artifact reference, **When** it is applied, **Then** it is accepted.
4. **Given** a manifest declaring a git source with no ref, **When** it is applied, **Then** it is accepted and the ref is treated as the documented default.

---

### User Story 3 - Invalid source declarations are rejected at apply time (Priority: P1)

A Developer who makes a mistake in the source block (declares two source types, declares none, or omits a field the chosen type requires) gets a clear rejection when they apply the manifest, before anything is scheduled.

**Why this priority**: Rejecting bad input at admission is the cheapest place to catch it, especially in GitOps flows where the alternative is a silently broken probe discovered hours later.

**Independent Test**: Apply manifests with zero source types, two source types, and a source type missing a required field, and confirm each is rejected with a message naming the problem.

**Acceptance Scenarios**:

1. **Given** a manifest declaring both a git and an OCI source, **When** it is applied, **Then** it is rejected with a message stating that exactly one source type must be set.
2. **Given** a manifest with an empty source block, **When** it is applied, **Then** it is rejected with a message stating that exactly one source type must be set.
3. **Given** a manifest declaring a bucket source with a provider outside s3, gcs, and azure, **When** it is applied, **Then** it is rejected with a message listing the allowed providers.
4. **Given** a manifest declaring a git source without a repository URL, **When** it is applied, **Then** it is rejected with a message naming the missing field.
5. **Given** an existing valid SyntheticTest, **When** a Developer edits it to switch from one source type to another (removing the old one), **Then** the edit is accepted.

---

### User Story 4 - Credentials stay out of the resource (Priority: P2)

A Cluster Operator wants assurance that no SyntheticTest ever holds a secret value. Source types that need credentials reference them: first by running under a ServiceAccount with workload identity, and only as a fallback by naming a Secret that already exists in the namespace.

**Why this priority**: SyntheticTests are committed to git and visible to anyone who can read the namespace. A schema that accepts tokens or keys inline would leak credentials. This must be right from the first version of the schema because removing a field later is a breaking change.

**Independent Test**: Inspect the published schema and confirm no source type has a field that accepts a credential value directly; every credential-bearing type offers a ServiceAccount name and/or a Secret reference instead.

**Acceptance Scenarios**:

1. **Given** the published source schema, **When** a reviewer inspects every source type, **Then** no field accepts a password, token, key, or other secret value.
2. **Given** a bucket source, **When** the Developer specifies a ServiceAccount name, **Then** that is the declared credential path and no Secret reference is required.
3. **Given** a git, bucket, or OCI source, **When** the Developer names a Secret, **Then** the resource stores only the Secret's name, not its contents.

---

### User Story 5 - Source types that are declared but not yet runnable fail loudly (Priority: P2)

Between this feature shipping and the git, bucket, and OCI fetchers shipping, a Developer may apply a SyntheticTest using one of those source types. Instead of scheduling a run that silently has no tests, the operator reports on the SyntheticTest that the source type is not yet supported and does not schedule it.

**Why this priority**: The schema intentionally lands ahead of the fetchers. Without this behaviour, an accepted-but-inert resource looks healthy while monitoring nothing.

**Independent Test**: Apply a valid git-source SyntheticTest to an operator without git fetching, and confirm the resource shows a not-supported condition and no scheduled workflow exists for it.

**Acceptance Scenarios**:

1. **Given** an operator that cannot yet fetch git sources, **When** a valid git-source SyntheticTest is applied, **Then** its status reports that the source type is not supported by this operator version, and no scheduled execution is created.
2. **Given** that same resource, **When** it is edited to use an inline source, **Then** the not-supported condition clears and the test is scheduled normally.

---

### User Story 6 - Source contract is documented (Priority: P3)

A contributor implementing a new source type (or a Cluster Operator debugging one) can read a single documented contract describing what every source must do: place the test files in the runner's test directory, report the revision it fetched, and finish either successfully or with a classified error.

**Why this priority**: The contract is what lets #16, #17, #18, #19, and #20 be built independently and behave consistently. It has no runtime effect on its own.

**Independent Test**: A reviewer reads the contract document and can answer, for a hypothetical new source type: where files go, what revision string to report, and how a failure must be reported, without reading code.

**Acceptance Scenarios**:

1. **Given** the published contract, **When** a reviewer reads it, **Then** it states the destination for fetched test files, the revision a source must report, and the requirement to exit successfully or with a classified error.
2. **Given** the published contract, **When** a reviewer compares it with the inline source, **Then** inline is described as satisfying the same contract.

---

### Edge Cases

- **Both the pre-existing inline form and an explicit source type set**: rejected, because that is two source types.
- **Inline content exceeding the size the cluster can store in a single resource**: rejected at apply time by the cluster's own size limits; the documentation points users with large suites to the external source types.
- **Git path pointing at a single file versus a directory**: both are valid inputs to the schema; how they are fetched is decided in #18.
- **Ref given as a branch, tag, or commit SHA**: all accepted as free-form strings; resolution to an exact revision is #16.
- **OCI reference without a tag or digest**: accepted by the schema; the documentation recommends pinning by tag or digest so the reported revision is meaningful.
- **Secret named but absent from the namespace**: not checked at apply time (consistent with how artifact storage credentials work today); it surfaces as a fetch failure once fetching exists (#17).
- **Unknown fields inside a source type**: rejected, so typos (for example `refs` instead of `ref`) are caught at apply time rather than silently ignored.
- **Downgrade of the operator to a version without the union**: out of scope; resources using non-inline source types are not expected to work on an older operator.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The SyntheticTest `spec.source` field MUST be a union in which exactly one of the following source types is set: `inline`, `git`, `bucket`, `oci`.
- **FR-002**: The cluster MUST reject at apply time any SyntheticTest whose source sets zero source types or more than one, with an error message stating that exactly one source type must be set.
- **FR-003**: SyntheticTests valid before this change (inline test code as a string under `spec.source.inline`) MUST remain valid, MUST be stored unchanged, and MUST reconcile to the same scheduled execution they produced before the change. This compatibility MUST hold for at least one further API version after this change ships.
- **FR-004**: The `git` source type MUST accept a repository URL (required), a ref (optional, defaulting to `main`), a path within the repository (optional, defaulting to the repository root), and an optional Secret reference.
- **FR-005**: The `bucket` source type MUST accept a provider restricted to `s3`, `gcs`, or `azure` (required), a URL identifying the bucket location (required), an optional ServiceAccount name, and an optional Secret reference.
- **FR-006**: The `oci` source type MUST accept an artifact reference (required) and an optional list of pull Secret references.
- **FR-007**: No source type MUST have a field that accepts a credential value directly. Credentials MUST be expressed only as a ServiceAccount name (preferred, for workload identity) or a reference to an existing Secret in the same namespace (fallback).
- **FR-008**: Source types MUST reject unknown fields at apply time.
- **FR-009**: Required fields within a chosen source type MUST be enforced at apply time with error messages that name the missing or invalid field.
- **FR-010**: The schema MUST NOT expose fields belonging to the underlying execution engine's artifact mechanism; every source field MUST be a Downlink-defined field that the operator translates internally.
- **FR-011**: When a SyntheticTest declares a source type the running operator cannot yet fetch, the operator MUST report a status condition stating the source type is not supported by this operator version and MUST NOT create or keep a scheduled execution for that test.
- **FR-012**: Changing a SyntheticTest from one source type to another MUST be permitted, and the operator MUST reconcile to the new source.
- **FR-013**: The project MUST publish a source contract stating that every source type, including inline: (a) places the test files in the runner's test directory, (b) reports the revision of the content it placed, and (c) completes either successfully or with an error drawn from a classified set (the classification itself is defined in #17).
- **FR-014**: The user-facing documentation and the example manifests MUST show one example per source type and MUST describe the credential order (workload identity first, Secret reference as fallback).

### Key Entities

- **Test Source**: Where a SyntheticTest's Playwright test code comes from. Exactly one source type per SyntheticTest. Every source type satisfies the Source Contract.
- **Inline Source**: Test code embedded in the SyntheticTest itself. The only source type the operator can execute after this feature ships.
- **Git Source**: A repository URL, ref, and path within the repository; optionally a Secret reference for private repositories.
- **Bucket Source**: A storage provider (s3, gcs, or azure), a bucket URL, and a credential path (ServiceAccount name or Secret reference).
- **OCI Source**: A reference to an artifact in an OCI registry, plus optional pull Secrets.
- **Source Contract**: The documented promise every source type keeps: files in the test directory, a reported revision, and a successful or classified-error outcome.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: 100% of SyntheticTest manifests that were valid before the change are accepted after the upgrade and produce the same scheduled execution and test file content.
- **SC-002**: 100% of manifests that set zero or multiple source types are rejected at apply time, before any scheduled execution is created.
- **SC-003**: Every rejection of an invalid source block names the offending field or rule, so a Developer can fix the manifest without consulting the operator logs.
- **SC-004**: A reviewer inspecting the schema finds zero fields that accept a credential value directly.
- **SC-005**: A SyntheticTest using a not-yet-supported source type shows the not-supported condition within one reconcile cycle and never results in a scheduled run.
- **SC-006**: A contributor unfamiliar with the operator can describe, from the contract document alone, the three obligations a new source type must meet.

## Assumptions

- **Inline stays a string.** The issue sketches `inline: {...}` as an object, but `spec.source.inline` already exists today as a string. Retyping it would be a breaking change under the project constitution (which requires a MAJOR version for retyped CRD fields). This spec keeps `inline` as the existing string so that existing resources are compatible by construction, and reads "move under `source.inline`" as already satisfied. If a structured inline form (for example multiple files) is wanted later, it is added as a new field alongside, not by retyping.
- **Scope is the schema, the not-supported guard, and the contract document.** Fetching from git, bucket, and OCI sources is delivered by #18, #19, and #20. Recording the resolved revision on a SyntheticTestRun is #16. Fetch failure classification is #17.
- **The previously reserved `source.s3` placeholder** mentioned in ADR 0008 is superseded by the `bucket` source type with `provider: s3`; no `s3` field is added.
- **No ConfigMap source type** is offered, because the operator already renders inline tests into a ConfigMap and a separate type would add nothing.
- **Secret references are by name in the same namespace** as the SyntheticTest, matching how artifact storage credentials are referenced today. Their existence is not validated at apply time.
- **The runner's test directory** is the path the runner already reads tests from (today `/app/tests`, per ADR 0008). The issue's `/tests` is read as "the runner's test directory", not as a new path.
- **The default git ref is `main`**, as shown in the issue's example.
- **The API version stays `v1alpha1`.** The change is additive, so it ships as a MINOR operator release.
