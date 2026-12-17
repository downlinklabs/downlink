# Feature Specification: Classify Fetch Failures Separately from Test Failures

**Feature Branch**: `005-fetch-failure-classification`

**Created**: 2026-12-14

**Status**: Draft

**Input**: User description: "gh issue 17 — Classify fetch failures separately from test failures (part of epic #14: external test sources for SyntheticTest)"

## Context

Epic #14 lets teams keep Playwright tests in storage they already own (git, object storage, OCI registries). One of its principles is that fetch failures are distinct from test failures. The Source Contract (ADR 0011) requires every source to finish either successfully or "with an error from a classified set", and says a failed fetch must not start the test step and must be distinguishable from a test failure. This feature defines that classified set and makes the distinction visible.

The problem it solves: if a shared storage backend is down or its credentials expire, every SyntheticTest reading from it fails at once. Today that would look exactly like thousands of application outages: every run is `Failed`, the probe metrics record a failure for every test, and every test-failure alert fires. The people paged (Developers who own the probes) can do nothing about it; the person who can (the Cluster Operator who owns the storage wiring) gets no clear signal.

After this feature, a run whose source could not be fetched ends in its own phase with a reason, is counted on its own metric, and does not count as a test failure.

Feature 004 (#16) already guarantees that such a run records its source type and leaves its revision empty. Only `inline` is runnable today; the git, bucket and OCI fetchers (#18, #19, #20) will report their failures through the mechanism this feature defines.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - A fetch failure is not reported as a test failure (Priority: P1)

A Developer's probe runs while the storage holding its tests is unavailable. The SyntheticTestRun ends in a distinct `SourceFetchFailed` phase, not `Failed`, and it does not count as a failed probe in the Developer's test metrics or alerts.

**Why this priority**: This is the core promise of the issue. Without it, a storage outage is indistinguishable from an application outage.

**Independent Test**: Run a SyntheticTest whose fetch step is made to fail, read the resulting SyntheticTestRun, and confirm its phase is `SourceFetchFailed`, the test step never ran, and no failed-test observation was recorded for it in the probe metrics.

**Acceptance Scenarios**:

1. **Given** a SyntheticTest whose source cannot be fetched, **When** a run ends, **Then** its SyntheticTestRun phase is `SourceFetchFailed` and the test step was never started.
2. **Given** a SyntheticTest whose source is fetched successfully but whose tests fail, **When** the run ends, **Then** its phase is `Failed`, exactly as today.
3. **Given** a run that ended in `SourceFetchFailed`, **When** the probe test-duration metric is read, **Then** no observation for that run appears under any status.
4. **Given** a run that ended in `SourceFetchFailed`, **When** the SyntheticTest is read, **Then** its last-run phase is `SourceFetchFailed`.

---

### User Story 2 - Know why the fetch failed (Priority: P1)

A Developer or Cluster Operator looking at a fetch-failed run sees a reason code (for example `Unauthorized` or `NotFound`) and a human-readable message, so they know whether to fix credentials, a path, a network route, or the bundle itself.

**Why this priority**: A distinct phase tells you it is not the app; the reason tells you what to fix. Both are needed to act.

**Independent Test**: Cause each reason in turn (bad credentials, missing object, unreachable endpoint, corrupt bundle, wrong media type) with a test fetch step, and confirm each run records the matching reason code and a message.

**Acceptance Scenarios**:

1. **Given** a fetch that fails because credentials are rejected, **When** the run ends, **Then** its fetch-failure reason is `Unauthorized`.
2. **Given** a fetch that fails because the referenced content does not exist, **When** the run ends, **Then** the reason is `NotFound`.
3. **Given** a fetch that does not complete within its time limit, **When** the run ends, **Then** the reason is `Timeout`.
4. **Given** a fetch that cannot reach the storage endpoint at all (DNS failure, connection refused), **When** the run ends, **Then** the reason is `Unreachable`.
5. **Given** fetched content that is not a valid test bundle (corrupt archive, missing test files), **When** the run ends, **Then** the reason is `InvalidBundle`.
6. **Given** fetched content of a media type the source does not accept, **When** the run ends, **Then** the reason is `UnsupportedMediaType`.
7. **Given** a fetch that fails without reporting a recognised reason, **When** the run ends, **Then** the phase is still `SourceFetchFailed` and the reason is `Unknown`.
8. **Given** any fetch-failed run, **When** it is returned by the API server, **Then** the response includes its phase, reason and message.

---

### User Story 3 - Monitor fetch failures as an infrastructure signal (Priority: P2)

A Cluster Operator watches a metric of fetch failures broken down by source type and reason. When a storage backend goes down, they see one clear spike (for example, `bucket` / `Unreachable`) instead of a wall of test failures.

**Why this priority**: The phase and reason make individual runs readable; the metric makes a fleet-wide storage problem visible at a glance and alertable by the right owner.

**Independent Test**: Cause fetch failures for several SyntheticTests and confirm the fetch-failure metric increases once per failed run, labelled with the right source type and reason, while the probe test-duration metric is unchanged.

**Acceptance Scenarios**:

1. **Given** N runs that end in `SourceFetchFailed` with source type `bucket` and reason `Unreachable`, **When** the metric is read, **Then** its count for that source type and reason has increased by N.
2. **Given** runs that end in `Succeeded` or `Failed`, **When** the metric is read, **Then** it has not changed.

---

### User Story 4 - Know what to alert on (Priority: P3)

A Developer or Cluster Operator reads the documentation and learns the recommended default: alert Developers on test failures; do not page on fetch failures, and route fetch-failure alerts (if any) to whoever owns the storage and credentials.

**Why this priority**: The separation only pays off if alerts are wired accordingly. It is documentation, so it can land after the mechanism.

**Independent Test**: Follow the documentation to set up the recommended alerts, cause a fetch failure, and confirm the test-failure alert does not fire.

**Acceptance Scenarios**:

1. **Given** the documentation, **When** a reader looks for alerting guidance, **Then** they find example rules for test failures and for fetch failures, and an explanation of why test-failure alerts exclude fetch failures by default.

---

### Edge Cases

- **Fetch succeeds, tests fail**: phase is `Failed`, no fetch-failure reason, the fetch-failure metric does not change. The test failed against the code that was fetched.
- **Fetch succeeds, then the run is cancelled or the runner crashes**: phase is `Failed` as today; a failure after content was placed is never a fetch failure.
- **Fetch fails, but the fetch step did not report a reason**: phase `SourceFetchFailed`, reason `Unknown`. A failure in the fetch step is never reported as a test failure because it lacks a reason.
- **Fetch times out**: phase `SourceFetchFailed`, reason `Timeout`. One exception: if the whole run hits its overall time limit while test files are still downloading straight into the test container, the platform reports that exactly like a test that ran too long, so it stays `Failed` (see research R3).
- **Fetch retries internally and eventually succeeds**: the run is not a fetch failure; only the final outcome of the fetch counts.
- **Inline source**: inline code is placed by the cluster itself, not fetched from external storage, so inline runs never end in `SourceFetchFailed`. A run whose inline code could not be mounted keeps today's behaviour (`Failed` or `Error`).
- **Revision on a fetch-failed run**: empty, as already defined by feature 004. A fetch-failed run never reports a revision.
- **Message contains secrets**: the message shown on the run and through the API must not contain credentials, tokens or signed URLs. Endpoint and path names may appear.
- **Very long failure messages**: shortened to a bounded length rather than rejected.
- **Runs created before this feature**: keep their existing phase (`Succeeded` / `Failed`) and have no fetch-failure reason. They are not reclassified.
- **Tools that only know `Succeeded`, `Failed` and `Running`**: they will see a fourth terminal phase. Treating it as "not succeeded" is safe; treating it as "failed" reintroduces the problem this feature solves, which the documentation calls out.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: A SyntheticTestRun whose source could not be fetched (or placed) MUST end in the phase `SourceFetchFailed`, distinct from `Succeeded`, `Failed` and `Running`.
- **FR-002**: A SyntheticTestRun whose source was placed successfully MUST NOT end in `SourceFetchFailed`; any later failure keeps the existing `Failed` phase.
- **FR-003**: A run that ends in `SourceFetchFailed` MUST NOT have started its test step.
- **FR-004**: Every `SourceFetchFailed` run MUST record a fetch-failure reason from this fixed set: `Unauthorized`, `NotFound`, `Timeout`, `Unreachable`, `InvalidBundle`, `UnsupportedMediaType`, `Unknown`. A fetch step that fails without reporting a reason from the set MUST be recorded as `Unknown`.
- **FR-005**: Every `SourceFetchFailed` run MUST record a human-readable message describing the failure, bounded in length, and the message MUST NOT contain credentials, tokens or signed URLs.
- **FR-006**: The way a fetch step reports its reason MUST be the same for every source type, so each fetcher (#18, #19, #20) only has to report a reason and needs no changes to how it is recorded or counted. This becomes part of the Source Contract in ADR 0011.
- **FR-007**: The SyntheticTest's last-run phase MUST reflect `SourceFetchFailed` when its most recent run ended that way.
- **FR-008**: Runs that end in `SourceFetchFailed` MUST NOT be recorded in the probe test-duration metric under any status.
- **FR-009**: The operator MUST expose a fetch-failure counter that increases by one for each run ending in `SourceFetchFailed`, labelled at least by source type and reason, plus the same test-identity labels the probe metrics already carry. It MUST NOT carry revision or message labels.
- **FR-010**: The API server MUST return the `SourceFetchFailed` phase, the reason and the message for fetch-failed runs, in both run listings and single-run responses, and MUST treat `SourceFetchFailed` as a finished (not running) run.
- **FR-011**: The change MUST be additive: no existing SyntheticTestRun or SyntheticTest field is removed or retyped, and runs created before this feature remain valid and are returned unchanged.
- **FR-012**: Documentation MUST describe the new phase, each reason code and what typically causes it, the new metric, and the recommended default alerting: alert on test failures, not on fetch failures; route fetch-failure alerts, if any, to the owner of the storage and credentials. It MUST include example alert rules for both.
- **FR-013**: ADR 0011 MUST be updated to name the classified reason set and the reporting mechanism, replacing its forward reference to #17.

### Key Entities

- **SyntheticTestRun**: The record of one execution of a SyntheticTest. Gains a fourth terminal phase, `SourceFetchFailed`, and, for runs in that phase, a fetch-failure record.
- **Fetch Failure**: Why a run's source could not be placed: a reason code from the fixed set and a short, secret-free message. Present only on `SourceFetchFailed` runs.
- **Fetch Failure Reason**: One of `Unauthorized`, `NotFound`, `Timeout`, `Unreachable`, `InvalidBundle`, `UnsupportedMediaType`, `Unknown`. Stable values that may be used in alerts and dashboards.
- **Fetch Failure Metric**: A count of fetch-failed runs by source type, reason and test identity. The infrastructure-health counterpart to the probe metrics.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: When the source for every SyntheticTest in a cluster is made unavailable, 0 runs end in `Failed` and 0 failed-test observations are recorded; 100% of the affected runs end in `SourceFetchFailed`.
- **SC-002**: 100% of `SourceFetchFailed` runs carry a reason from the fixed set and a non-empty message.
- **SC-003**: For each of the six specific reasons, a deliberately induced failure of that kind is recorded with that reason in 100% of trials.
- **SC-004**: During a simulated storage outage, a Cluster Operator can identify the affected source type and reason from a single metric query in under one minute.
- **SC-005**: The fetch-failure metric's count matches the number of `SourceFetchFailed` runs for the same period in 100% of checks.
- **SC-006**: Following the documented default alerting, a fetch failure triggers 0 test-failure alerts.
- **SC-007**: Every run recorded before the upgrade is still returned by the API server after it, with no errors and its original phase.

## Assumptions

- **A distinct phase rather than a condition on `Failed`.** The issue allows either. A condition would leave the phase `Failed`, so every existing consumer that keys on `Failed` (probe metric status, last-run phase, alerts, the API) would keep treating a storage outage as a test failure. A distinct phase makes the separation the default.
- **`Unreachable` and `Unknown` are added to the issue's five reasons.** "Storage backend is down" usually shows up as an unreachable endpoint rather than a timeout, and ADR 0011 already lists "unreachable" as an example. `Unknown` guarantees every fetch failure is still classified as a fetch failure even when a fetcher cannot say why.
- **Reason codes use Kubernetes-style PascalCase** (`NotFound`, `Unauthorized`), matching existing reasons such as `UnsupportedSourceType`. The same strings are used as metric label values.
- **Fetch failures are not retried by Downlink within a run.** The next scheduled run is the retry. Individual fetchers may retry internally before reporting a final outcome.
- **The mechanism is proven with inline plus a simulated fetch step.** Only inline is runnable today, and it rarely fails to place. Tests exercise the classification with a fetch step made to fail with each reason; the real fetchers (#18, #19, #20) map their own errors onto the set.
- **No change to the reporter or step metrics.** A fetch-failed run never starts the test step, so the Playwright reporter never runs and no step metrics are pushed.
- **No Grafana dashboard change is required.** The metric is available for dashboards and alerts; adding panels is optional follow-up. There is no Downlink UI.
- **No backfill.** Existing `Failed` runs are not reclassified.
- **The SyntheticTestRun API version stays `v1alpha1`.** Adding a phase value and an optional field is additive and ships as a MINOR operator release. Consumers that hard-code the three existing phases should be updated, which the release notes call out.
