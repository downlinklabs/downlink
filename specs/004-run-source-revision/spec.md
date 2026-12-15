# Feature Specification: Record Resolved Source Revision on SyntheticTestRun

**Feature Branch**: `004-run-source-revision`

**Created**: 2026-12-14

**Status**: Draft

**Input**: User description: "gh issue 16 — Record resolved source revision on SyntheticTestRun (part of epic #14: external test sources for SyntheticTest)"

## Context

Epic #14 lets teams keep Playwright tests in storage they already own. One of its principles is that every run records the exact revision it executed, so "did the test change or did the site break?" is always answerable. Feature 003 (#15) defined the `spec.source` union and a Source Contract (ADR 0011) whose second obligation is "report a revision": one string that identifies exactly the content a source placed in the runner's test directory.

This feature is where that revision lands. Each SyntheticTestRun records which source type it ran and the immutable revision of the test code it executed, and that record can be retrieved from the cluster and from the Downlink API server. There is no Downlink UI yet, and Grafana dashboards and probe metrics deliberately do not carry the revision (see Assumptions).

| Source type | Revision |
|-------------|----------|
| `inline` | Content hash of the inline test code |
| `git` | Resolved commit SHA |
| `bucket` | Object version or ETag; a manifest hash when the source is a prefix of many objects |
| `oci` | Manifest digest |

Only `inline` is runnable today. Git, bucket, and OCI fetchers (#18, #19, #20) will report their revisions through the mechanism this feature defines; this feature does not implement those fetchers.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - See exactly what test code a run executed (Priority: P1)

A Developer investigating a failed probe opens the SyntheticTestRun and sees which source type the run used and the exact revision of the test code it executed.

**Why this priority**: This is the core promise of the issue. Without it, the API has nothing to return.

**Independent Test**: Run an inline SyntheticTest, read the resulting SyntheticTestRun from the cluster, and confirm it shows source type `inline` and a revision that matches the content hash of the inline code that ran.

**Acceptance Scenarios**:

1. **Given** an inline SyntheticTest, **When** a run completes (succeeded or failed), **Then** its SyntheticTestRun status shows source type `inline` and a revision equal to the content hash of the inline code.
2. **Given** an inline SyntheticTest whose code has not changed, **When** it runs twice, **Then** both SyntheticTestRuns show the same revision.
3. **Given** an inline SyntheticTest, **When** its code is edited and it runs again, **Then** the new SyntheticTestRun shows a different revision from the run before the edit.
4. **Given** a run that started before an edit to the SyntheticTest and finished after it, **When** its SyntheticTestRun is read, **Then** the revision reflects the code the run actually executed, not the edited code.

---

### User Story 2 - Answer "did the test change or did the site break?" (Priority: P1)

A Developer sees a probe start failing. They compare the last passing run with the first failing run. If the revisions differ, the test code changed; if they are identical, the test code did not change and the cause lies elsewhere (the site, the environment).

**Why this priority**: This is the question the epic exists to answer. It is the user value behind recording the revision.

**Independent Test**: Produce a passing run, edit the inline test so it fails, produce a failing run, and confirm the two runs show different revisions. Then cause a failure without editing the test (for example by pointing the target at an unavailable page through the environment) and confirm the passing and failing runs show the same revision.

**Acceptance Scenarios**:

1. **Given** a passing run followed by a failing run with no change to the test code, **When** the Developer compares them, **Then** both show the same source type and revision.
2. **Given** a passing run followed by a failing run after the test code was changed, **When** the Developer compares them, **Then** the revisions differ.

---

### User Story 3 - Retrieve the revision from the API server (Priority: P2)

A Developer or tool that uses the Downlink API server rather than the cluster directly gets the source type and revision for each run, in both run listings and single-run responses.

**Why this priority**: The API server is how anything other than `kubectl` (scripts, CI, a future UI) reads run history. The record exists after Story 1, but it must be reachable through the API.

**Independent Test**: Request a run from the API server and confirm the response includes source type and revision matching the SyntheticTestRun.

**Acceptance Scenarios**:

1. **Given** a completed run with a recorded revision, **When** the Developer requests that run from the API server, **Then** the response includes its source type and revision.
2. **Given** a run recorded before this feature shipped (no source information), **When** it is returned by the API server, **Then** it is returned without source information and nothing errors.

---

### Edge Cases

- **Run fails before the source is placed** (for example, a future fetch failure for git/bucket/oci): the run still records the source type; the revision is left empty because no content was placed. The run is not given a guessed or "latest" revision.
- **Run fails after the source is placed** (an ordinary test failure): the revision is recorded, since the tests that failed were that revision.
- **SyntheticTest edited or deleted while a run is in flight**: the run records the revision it actually executed, captured at the time the source was placed, not read back from the SyntheticTest when the run completes.
- **Inline code that differs only in trailing whitespace or line endings**: produces a different revision. The revision identifies exact content; no normalization is applied.
- **Runs created before this feature shipped**: have no source information. They remain valid, are returned as-is, and are not backfilled.
- **Source type switched between runs** (for example, inline to git once the git fetcher exists): each run records its own source type, so comparing two runs across the switch shows both the type and the revision changed.
- **Bucket source pointing at a prefix of many objects**: the revision is a single value derived from the set of objects and their versions, so any added, removed, or changed object yields a different revision (implemented with #19).
- **Mutable references** (a git branch, an OCI tag): the recorded revision is the resolved immutable value (commit SHA, manifest digest), never the branch or tag name.
- **Very long revision strings** (for example, a full manifest digest): stored and returned in full, never truncated.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Every SyntheticTestRun created after this feature ships MUST record, in its status, the source type of the run (`inline`, `git`, `bucket`, or `oci`) as `status.source.type`.
- **FR-002**: Every SyntheticTestRun whose source content was placed in the runner's test directory MUST record the immutable revision of that content as `status.source.revision`, for both succeeded and failed runs.
- **FR-003**: When a run ends before its source content was placed, the SyntheticTestRun MUST record the source type and MUST leave the revision empty rather than recording a guessed or current revision.
- **FR-004**: The recorded revision MUST be the revision the run actually executed, determined when the source content is placed, and MUST NOT be derived from the state of the SyntheticTest at the time the run completes.
- **FR-005**: For the `inline` source type, the revision MUST be a content hash of the exact inline test code, written with an algorithm prefix (for example `sha256:<hex>`), so identical code always yields the same revision and any change yields a different one.
- **FR-006**: The revision for each other source type MUST follow the Source Contract in ADR 0011: resolved commit SHA for `git`, object version or ETag (or a manifest hash for a prefix) for `bucket`, and manifest digest for `oci`. The mechanism that carries the revision from a run to its SyntheticTestRun MUST be the same for every source type, so each fetcher (#18, #19, #20) only has to report its revision and needs no changes to how it is recorded.
- **FR-007**: The API server MUST include the source type and revision in every SyntheticTestRun it returns, in both run listings and single-run responses.
- **FR-008**: SyntheticTestRuns with no source information (created before this feature) MUST remain valid and MUST be returned by the API server without source information and without error.
- **FR-009**: The source revision MUST NOT be added to probe metrics, either as a label or as exemplar data. The run record is the single place it is recorded.
- **FR-010**: Adding source information to SyntheticTestRun MUST be additive: no existing SyntheticTestRun field is removed or retyped.
- **FR-011**: The Source Contract documentation (ADR 0011) and user-facing documentation MUST describe where the revision appears (run status, API) and how to use it to compare two runs.

### Key Entities

- **SyntheticTestRun**: The record of one execution of a SyntheticTest. Gains a source record in its status.
- **Run Source Record**: What a single run executed: the source type and the resolved revision. The revision may be empty only when the run ended before any content was placed.
- **Revision**: An immutable identifier for exactly the test content a run executed. Equal revisions mean identical test code; different revisions mean the code differed. Its form depends on the source type (content hash, commit SHA, object version/ETag/manifest hash, manifest digest).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: 100% of SyntheticTestRuns created after the feature ships record a source type, and 100% of those whose source content was placed record a non-empty revision.
- **SC-002**: For any two runs of the same SyntheticTest, a Developer can determine whether the test code changed between them in under 30 seconds, by comparing two values returned by the API server or shown on the SyntheticTestRuns, without reading the SyntheticTest's history.
- **SC-003**: Two runs of unchanged inline code record identical revisions in 100% of cases; a run after any edit to the inline code records a different revision in 100% of cases.
- **SC-004**: The source type and revision returned by the API server match the SyntheticTestRun status for 100% of runs.
- **SC-005**: Every run recorded before the upgrade is still returned by the API server after it, with no errors.

## Assumptions

- **Only inline produces revisions at first.** Inline is the only runnable source type until #18, #19, and #20 ship. This feature defines and proves the recording path with inline; each fetcher reports its own revision through it.
- **Fetch failure classification is #17.** This feature records type and revision; it does not classify why a fetch failed. It only guarantees that a run which ended before placing content has an empty revision.
- **No revision on metrics.** The issue asks for the revision on metrics only "where it makes sense". It doesn't make sense here: a revision label would create a new time series per test edit, and exemplars are sampled, need OpenMetrics exposition and opt-in Prometheus storage, and would only duplicate what the run record already answers. Correlating a metric change with a revision is done by comparing the runs around it. Exemplars can be added later as a separate feature without changing this design.
- **No UI work.** Downlink has no UI yet. The only dashboards are Grafana, which reads from Prometheus. Because the revision is kept off metrics, Grafana does not show it in this feature. The CRD status and the API server are the supported ways to retrieve it. Surfacing it in Grafana or a future UI is a separate feature.
- **Inline hashing uses SHA-256** over the exact stored inline string, matching the `sha256:<hex>` example in ADR 0011.
- **No backfill.** Runs created before this feature are not retroactively given a source record; their content cannot be reliably reconstructed.
- **The SyntheticTestRun API version stays `v1alpha1`.** The change is additive, so it ships as a MINOR operator release.
