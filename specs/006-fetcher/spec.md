# Feature Specification: Fetcher

**Feature Branch**: `006-fetcher`

**Created**: 2026-12-20

**Status**: Draft

**Input**: User description: "gh issue 30 (split from #18) — a separate fetcher that handles pulling and caching test source for SyntheticTests (part of epic #14: external test sources for SyntheticTest)"

## Context

Epic #14 lets teams keep Playwright tests in storage they already own (git, object storage, OCI registries). Feature 003 (#15) defined where a SyntheticTest declares its source. Feature 004 (#16) defined how a run records the revision it executed. Feature 005 (#17) defined how a run that could not fetch its source is classified. No external source runs yet.

This feature adds the **fetcher**, a separate Downlink component. It pulls test content from where teams keep it, keeps a prepared copy of each revision, and serves those copies to runs inside the cluster. Runs never contact the team's storage. They download an already-prepared copy of a known revision. Every external source type (git in #18, bucket in #19, OCI in #20) plugs into this server instead of each building its own fetch path.

This feature proves the server end to end with **public git repositories over https**. Private repositories, SSH, credentials and the rest of git's specifics are feature 007 (#18). Bucket and OCI sources follow in #19 and #20.

The Source Contract in ADR 0011 still holds: tests are placed in the runner's test directory, the run records the revision it executed, and the outcome is success or a classified fetch failure. What changes is **where** problems are reported. Pulling happens before any run, so pull problems are reported on the SyntheticTest. Runs only fail to fetch when they cannot download from the fetcher.

## Clarifications

### Session 2026-12-20

- Q: Should runs resolve and fetch source content themselves, or should a separate component pull and cache it? → A: A separate fetcher pulls and caches source. Runs download from it.
- Q: Is it acceptable for a run to use a revision up to one poll interval behind the source? → A: Yes.
- Q: Should source pull errors appear as failed runs or on the SyntheticTest? → A: On the SyntheticTest, as a condition. Runs fail with a fetch failure only when they cannot download prepared content from the fetcher.
- Q: One spec for the fetcher and git, or two? → A: Two. This spec is the fetcher, proved with public git over https; feature 007 covers git specifics.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - A public git source runs through the fetcher (Priority: P1)

A Developer writes a SyntheticTest whose source is a public git repository over https, with an optional branch, tag or full commit SHA and an optional path. The fetcher pulls it, the SyntheticTest reports its source as ready with the commit it resolved, and scheduled and on-demand runs execute the tests from that commit.

**Why this priority**: This is the tracer bullet. It proves pull, prepare, serve, download and record end to end with the simplest real source, and it is the first time any external source runs.

**Independent Test**: Apply a SyntheticTest pointing at a public https repository with a passing test under a subdirectory. Confirm the SyntheticTest becomes ready with the branch's current commit, then confirm a run is scheduled, downloads its content from the fetcher, and succeeds having executed only that subdirectory's tests.

**Acceptance Scenarios**:

1. **Given** a SyntheticTest with a public https git source and no ref, **When** it is applied, **Then** within one poll interval its source is ready with the full commit SHA of `main`, it is scheduled, and its runs execute the tests at that commit.
2. **Given** a git source whose `path` names a directory, **When** a run executes, **Then** only that directory's contents are in the runner's test directory.
3. **Given** a git source whose `path` names a single file, **When** a run executes, **Then** that file is in the runner's test directory.
4. **Given** a git source with no `path`, **When** a run executes, **Then** the whole repository is in the runner's test directory.
5. **Given** a git source whose `ref` is a tag or a full commit SHA, **When** a run executes, **Then** it runs the tests at that tag's commit or at that commit.
6. **Given** a ready SyntheticTest, **When** it is triggered on demand, **Then** the on-demand run executes the same prepared content a scheduled run would.
7. **Given** any run of a git-source SyntheticTest, **When** it executes, **Then** it makes no connection to the git host.

---

### User Story 2 - Every run records the exact revision it ran (Priority: P1)

A Developer compares the last passing run with the first failing run. Each run shows the full commit SHA it executed, though the SyntheticTest names a branch. Equal SHAs mean the tests did not change.

**Why this priority**: This is the epic's core question ("did the test change or did the site break?") and the reason for recording revisions in 004. A branch moves, so the revision has to be the resolved commit.

**Independent Test**: Run a SyntheticTest that tracks a branch, push a commit, wait one poll interval, and run again. Confirm the runs record different SHAs, each equal to the content that run executed.

**Acceptance Scenarios**:

1. **Given** a source tracking a branch, **When** a run completes (succeeded or failed), **Then** its SyntheticTestRun records source type `git` and the full commit SHA of the content it downloaded.
2. **Given** a source tracking a branch, **When** a commit is pushed, **Then** runs starting more than one poll interval after the push execute and record the new commit, with no edit to the SyntheticTest.
3. **Given** no push between two runs, **When** both complete, **Then** both record the same SHA.
4. **Given** a run created before the fetcher picked up a new commit, **When** that run completes, **Then** it records and executes the older commit it was created with, not the newer one.
5. **Given** a `ref` that is a tag, **When** a run completes, **Then** its revision is the commit the tag points to, never the tag name.

---

### User Story 3 - Source problems show on the SyntheticTest, and probes keep running on last good content (Priority: P1)

When the fetcher cannot pull a source, the SyntheticTest says so, with a reason the Developer can act on. If the source had been working and its declaration has not changed, runs continue on the last revision that was pulled successfully, so an outage of the team's storage does not turn every probe red.

**Why this priority**: Moving pull errors from runs to the SyntheticTest is the main behavioural change this feature makes to the Source Contract, and keeping probes running on last good content is the main operational benefit of a caching server.

**Independent Test**: Make a ready SyntheticTest's repository unreachable for several poll intervals. Confirm the SyntheticTest shows the reason and the last good commit, and that runs keep succeeding on that commit. Then apply a new SyntheticTest pointing at a missing repository, and confirm it shows `NotFound` and nothing is scheduled.

**Acceptance Scenarios**:

1. **Given** a repository URL, ref or path that does not exist, **When** the fetcher pulls, **Then** the SyntheticTest's source-ready condition is false with reason `NotFound`.
2. **Given** a host that cannot be resolved or refuses the connection, **When** the fetcher pulls, **Then** the reason is `Unreachable`.
3. **Given** a pull that does not finish within the time limit, **When** it is abandoned, **Then** the reason is `Timeout`.
4. **Given** a host that refuses the request as unauthorized, **When** the fetcher pulls, **Then** the reason is `Unauthorized`.
5. **Given** a failure the fetcher cannot identify, **When** it is reported, **Then** the reason is `Unknown`.
6. **Given** a SyntheticTest that was ready on commit X and whose source declaration is unchanged, **When** a later pull fails, **Then** the condition shows the failure and names X, and runs continue executing and recording X.
7. **Given** a SyntheticTest whose source declaration was just edited, **When** the pull for the new declaration fails, **Then** no further runs are scheduled until it succeeds. Content from the old declaration is never run under the new one.
8. **Given** a SyntheticTest that has never been ready, **When** its schedule fires or it is triggered on demand, **Then** no run is created, and the trigger request is refused with a message saying the source is not ready.
9. **Given** a failing pull that later succeeds, **When** the next poll completes, **Then** the condition returns to ready with the newly resolved commit.

---

### User Story 4 - Runs that cannot download are classified as fetch failures (Priority: P2)

A run whose content cannot be downloaded from the fetcher ends as a fetch failure with a reason, never as a test failure, and the test step never starts.

**Why this priority**: The fetcher is a dependency of every external-source run. When it is unavailable, that must be distinguishable from the site being down, as feature 005 requires.

**Independent Test**: Stop the fetcher, let a ready SyntheticTest's schedule fire, and confirm the run ends as `SourceFetchFailed` / `Unreachable`, with no test step and no probe metric observation. Restart the server and confirm the next run succeeds with no user action.

**Acceptance Scenarios**:

1. **Given** the fetcher is unavailable, **When** a run tries to download, **Then** the run ends `SourceFetchFailed` with reason `Unreachable`.
2. **Given** a run whose revision is no longer held by the fetcher, **When** it tries to download, **Then** it ends `SourceFetchFailed` with reason `NotFound`.
3. **Given** a download the fetcher refuses, **When** the run ends, **Then** the reason is `Unauthorized`.
4. **Given** any such run, **When** it ends, **Then** its revision is empty, the fetch-failure metric increments under source type `git`, and it is not counted as a test failure.
5. **Given** the fetcher restarted and lost its prepared content, **When** it is running again, **Then** it prepares the current revision of every source again without user action, and runs succeed once that is done.

---

### User Story 5 - One pull serves many tests (Priority: P2)

A team has many SyntheticTests reading different paths of the same repository and ref. The fetcher checks that repository once per poll interval and downloads each new commit once, however many tests use it and however often they run.

**Why this priority**: Probes run as often as every minute. Pulling per run or per test would hit git host rate limits and slow every run. Caching is the reason the fetcher exists.

**Independent Test**: Apply ten SyntheticTests sharing one repository and ref, each scheduled every minute. Over ten minutes with one push, confirm from the fetcher's metrics that the ref was checked at most once per poll interval and content was downloaded once per commit.

**Acceptance Scenarios**:

1. **Given** N SyntheticTests sharing a repository and ref, **When** no commit is pushed, **Then** the ref is checked at most once per poll interval in total and no content is downloaded again.
2. **Given** the same tests, **When** one commit is pushed, **Then** that commit's content is downloaded from the host once.

---

### User Story 6 - A team's prepared content is only available to its own runs (Priority: P2)

A Cluster Operator running Downlink for several teams needs assurance that a workload in one namespace cannot download another team's prepared tests from the fetcher.

**Why this priority**: The fetcher concentrates every team's test code in one place reachable from the cluster network. Without access control it would undo namespace isolation. This matters before private sources (007) exist, because the design must be right from the start.

**Independent Test**: From a pod in another namespace, and from a pod in the same namespace that is not a run of the SyntheticTest, try to download its prepared content using everything visible to that pod. Confirm both are refused.

**Acceptance Scenarios**:

1. **Given** a pod in a different namespace, **When** it requests a SyntheticTest's prepared content, **Then** the request is refused.
2. **Given** a request that does not carry the authorization issued for that SyntheticTest's runs, **When** it reaches the fetcher, **Then** it is refused.
3. **Given** a run of the SyntheticTest, **When** it requests its own prepared content, **Then** the request succeeds.

---

### User Story 7 - Operators can see the fetcher's health (Priority: P3)

A Cluster Operator sees, from metrics, how pulls are going by source type and outcome, and how stale each SyntheticTest's offered revision is, so they can alert on a storage backend or the fetcher itself.

**Why this priority**: Pull failures no longer appear as failed runs, so they need their own signal. Useful for operations, but no user flow depends on it.

**Independent Test**: Cause pull successes and failures, then read the fetcher's metrics and confirm the counts by source type and outcome, and that revision age grows while pulls fail.

**Acceptance Scenarios**:

1. **Given** pulls of several sources, **When** metrics are read, **Then** pull counts are broken down by source type and outcome (success or each failure reason).
2. **Given** a source whose pulls have been failing for 10 minutes, **When** metrics are read, **Then** its offered-revision age is at least 10 minutes.

---

### Edge Cases

- **Fetcher not installed or disabled**: external source types are reported as not supported by this installation, using the existing not-supported condition, and nothing is scheduled.
- **A run created just after a new commit is picked up**: it executes whichever revision it was created with. Recently superseded revisions are kept long enough to download.
- **Fetcher restarts without persistent storage**: runs that start before it has prepared content again end as `SourceFetchFailed` (`Unreachable` while it is down, `NotFound` while it re-prepares). No user action is needed.
- **Ref is an abbreviated SHA**: not resolvable. `NotFound`, with a message asking for the full SHA.
- **Path missing at the resolved commit**: `NotFound`, and that commit is not offered.
- **Path exists but holds no Playwright tests**: not a source failure; it surfaces as a test failure.
- **Very large repository or slow host**: only one commit and only the files under `path` are downloaded. Exceeding the time limit is `Timeout`.
- **Repository with submodules or large-file pointers**: not followed. Tests that depend on them fail as tests.
- **Private repository, or an SSH URL, before feature 007**: not ready. A private repository is reported as the host reports it (usually `NotFound` or `Unauthorized`). An SSH URL is reported as unsupported until 007.
- **SyntheticTest deleted**: its prepared content is released once no run needs it.
- **SyntheticTest switched between inline and git**: the operator reconciles to the new source. Inline tests do not use the fetcher.
- **Two SyntheticTests with the same repository and ref in different namespaces**: each namespace's tests get only their own prepared content (US6), even if the content is identical.
- **Many SyntheticTests and frequent schedules**: run downloads are served from prepared content. The git host only sees the per-interval checks (US5).

## Requirements *(mandatory)*

### Functional Requirements

**Fetcher**

- **FR-001**: Downlink MUST include a fetcher: a component, separate from the operator, that pulls test content for external sources, keeps a prepared copy per revision, and serves those copies to runs inside the cluster. The Helm chart MUST install and enable it by default.
- **FR-002**: The fetcher MUST check each source for a new revision at a regular poll interval (default 1 minute, configurable per installation, not per SyntheticTest) and immediately when a source declaration is created or changed.
- **FR-003**: The fetcher MUST support git sources over https (and plain http, for git servers inside the cluster) to repositories that need no credentials. Resolving a ref MUST produce a full commit SHA. Branches and tags MUST resolve to the commit they point to. Abbreviated SHAs MUST be rejected as `NotFound`.
- **FR-004**: For each resolved revision, the fetcher MUST prepare exactly the content the source declares at that revision (for git: the content at `path`, meaning a directory's contents, a single file, or the whole repository when `path` is empty). The prepared content MUST be exactly the files of the revision recorded for it.
- **FR-005**: The fetcher MUST check each distinct source (for git: repository, ref and, from 007 on, credentials) at most once per poll interval, and download each new revision of it at most once, however many SyntheticTests use it.
- **FR-006**: The fetcher MUST keep at least the current revision and the two before it for each SyntheticTest, and MUST release prepared content that no SyntheticTest references any more.
- **FR-007**: After losing its prepared content (for example, a restart without persistent storage), the fetcher MUST prepare the current revision of each source again without user action.
- **FR-008**: Prepared content MUST only be downloadable by runs of the SyntheticTest it was prepared for. Every other request MUST be refused.
- **FR-009**: Each pull MUST be bounded by a time limit (default 2 minutes, configurable per installation). A pull that exceeds it MUST be abandoned and reported as `Timeout`.
- **FR-010**: The fetcher MUST be the only Downlink component that contacts a source's storage for content. Runs MUST NOT contact it.

**Status on the SyntheticTest**

- **FR-011**: Each external-source SyntheticTest MUST report a source-ready condition and the revision currently offered to its runs. A failed pull MUST set the condition to false with a reason from `Unauthorized`, `NotFound`, `Unreachable`, `Timeout`, `Unknown` and a message free of credentials, and MUST name the last good revision when one is still offered.
- **FR-012**: The operator MUST schedule an external-source SyntheticTest only while prepared content exists for its current source declaration. If the declaration is unchanged since the last successful pull, a failed pull MUST NOT stop scheduling. If there has never been a successful pull for the current declaration, no run MUST be created and on-demand triggers MUST be refused with a not-ready message.
- **FR-013**: The operator MUST treat `git` as a supported source type when the fetcher is enabled for the installation, and as unsupported (using the existing not-supported condition, with a message saying the fetcher is not enabled) otherwise. Bucket and OCI remain unsupported until their features ship.

**Runs**

- **FR-014**: Each external-source run MUST download its prepared content from the fetcher into the runner's test directory before the test step starts.
- **FR-015**: Each external-source run MUST record its source type and the revision it downloaded, using ADR 0011's mechanism and with no source-type-specific code in how runs are recorded. The revision MUST be fixed when the run is created.
- **FR-016**: A run that cannot download its prepared content MUST end as `SourceFetchFailed` with an empty revision and a reason from the fixed set (server unreachable → `Unreachable`, content not held → `NotFound`, download refused → `Unauthorized`, download time limit → `Timeout`, otherwise `Unknown`), MUST NOT start the test step, and MUST be counted on the existing fetch-failure metric under its source type.

**Security**

- **FR-017**: The fetcher's download endpoint MUST NOT be reachable from outside the cluster through anything the chart installs.
- **FR-018**: Messages, conditions, logs and metrics MUST NOT contain the authorization used for downloads or any credential embedded in a source URL.
- **FR-019**: Content prepared for a SyntheticTest in one namespace MUST NOT be served to a run of a SyntheticTest in another namespace, even when the two declare the same source.

**API, observability, and documentation**

- **FR-020**: The SyntheticTest `spec` MUST NOT change. New status fields and any internal resource needed to coordinate the operator and the fetcher MUST be additive.
- **FR-021**: The fetcher MUST expose metrics for pulls by source type and outcome, and for each SyntheticTest's offered-revision age since its last successful check. Metrics MUST NOT carry revision, URL or message labels.
- **FR-022**: Documentation MUST describe the fetcher's role and installation options, the poll interval and the resulting delay after a change, the source-ready condition and each reason, what happens to runs when a pull fails, the remaining run-level fetch failures, and how download access is restricted.
- **FR-023**: A new ADR MUST record the fetcher decision. ADR 0011 MUST be amended: an external source's revision is fixed when a run is created, pull problems are reported on the SyntheticTest, and run-level fetch failures are limited to downloads from the fetcher.
- **FR-024**: The project MUST publish a working example manifest for a public git repository with a `path`.

### Key Entities

- **Fetcher**: The Downlink component that pulls, prepares, caches and serves test content for external sources. The only component that contacts a source's storage.
- **Prepared Source**: The content a source declares, at one resolved revision, ready for runs to download. Identified by the SyntheticTest it was prepared for and its revision. Kept for the current and recent revisions.
- **Source Status**: What a SyntheticTest reports about its external source: whether it is ready, the revision offered to runs, and, after a failed pull, the reason and message.
- **Resolved Revision**: The immutable identifier (for git, the full commit SHA) a source pointed at when the fetcher last checked it. Becomes the revision of every run created while it is current.
- **Download Authorization**: What a run presents to the fetcher to prove it is a run of the SyntheticTest whose content it requests.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: The published public-repository example becomes ready and runs to success when applied unchanged, in 100% of attempts against a healthy host.
- **SC-002**: 100% of external-source runs that downloaded their content record a revision equal to the content they executed.
- **SC-003**: After a commit is pushed to a tracked branch, every run created more than one poll interval (plus the time to pull it) later executes and records that commit.
- **SC-004**: For `NotFound`, `Unreachable` and `Timeout`, a deliberately induced pull failure shows that reason on the SyntheticTest within one poll interval in 100% of trials and is never recorded as a test failure.
- **SC-005**: While a git host is unreachable for 10 minutes, a previously ready SyntheticTest with an unchanged declaration keeps producing runs on its last good revision, none of which is a fetch failure or a test failure caused by the outage.
- **SC-006**: With 10 SyntheticTests sharing a repository and ref, the git host sees at most one ref check per poll interval and one content download per new commit for all 10 combined.
- **SC-007**: Download requests for a SyntheticTest's prepared content from any pod that is not one of its runs are refused in 100% of attempts.
- **SC-008**: While the fetcher is down, 100% of runs that try to download end as `SourceFetchFailed` / `Unreachable`, and after it recovers the next run succeeds with no user action.
- **SC-009**: Existing inline SyntheticTests produce the same scheduled execution and results after the upgrade as before it.

## Assumptions

- **Pull once, serve many.** Resolving and fetching inside each run would put source credentials in every run pod and hit the source's storage on every run. Resolving in the operator alone cannot get content into run pods. A dedicated server (similar in spirit to Flux's source-controller) owns pulling, credentials and caching. Flux is not required or reused.
- **Freshness is bounded by the poll interval.** Reacting to push webhooks is out of scope.
- **Last good content keeps probes running** only while the source declaration is unchanged. A changed declaration never runs old content.
- **One fetcher per installation**, a single replica restarted by Kubernetes on failure. High availability is out of scope.
- **Prepared content is not persistent by default.** It is prepared again after a restart. Persistent storage is an installation option.
- **Public https git only in this feature.** Private repositories, credentials, SSH and built-in SSH host keys are feature 007 (#18). The server design must let 007 add credentials without changing how runs download or report.
- **`InvalidBundle` and `UnsupportedMediaType`** do not arise from public git pulls. They stay in the reason set for bucket and OCI.
- **The runner's test directory** is the one defined in ADR 0011 (today `/app/tests`).
- **Submodules and large-file storage** are out of scope.
