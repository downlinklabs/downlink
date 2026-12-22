# Feature Specification: Git Test Source

**Feature Branch**: `007-git-source`

**Created**: 2026-12-16 (revised 2026-12-20: builds on the fetcher, feature 006)

**Status**: Draft

**Input**: User description: "gh issue 18 — Git source (part of epic #14: external test sources for SyntheticTest)"

## Context

Feature 006 adds the fetcher, which pulls, caches and serves test content for runs. It proves the design with public git repositories over https. This feature completes git as a source type on top of it. It adds private repositories over https and SSH, credentials from a Secret, verified SSH host keys, the full mapping of git errors to source reasons, and the examples and documentation a team needs to point Downlink at the repository where their Playwright tests already live.

Everything about polling, caching, serving, download access, run recording, the source-ready condition and last-good behaviour is defined in 006 and is not repeated here.

## Clarifications

### Session 2026-12-16

- Q: Where do SSH host keys come from? → A: Downlink ships known host keys for GitHub, GitLab and Bitbucket. Keys supplied in the referenced Secret are added to them. Verification cannot be turned off.

### Session 2026-12-20

- Q: Where are git credentials used? → A: Only by the fetcher (feature 006). Runs never receive them.
- Q: How do git authentication and ref errors appear? → A: On the SyntheticTest's source-ready condition (006 FR-011), not as failed runs.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Run tests from a private repository over https (Priority: P1)

A Developer's tests live in a private repository. They create a Secret in the SyntheticTest's namespace holding an access token and reference it from the git source. The fetcher pulls the repository with that token, and runs execute the tests.

**Why this priority**: Most teams' test code is private. https with a token is the most common setup and the issue requires a private example.

**Independent Test**: Apply a SyntheticTest with an https URL to a private repository and a Secret holding a read-only token. Confirm the source becomes ready and runs succeed.

**Acceptance Scenarios**:

1. **Given** a private repository, an https URL, and a referenced Secret holding a valid token, **When** the SyntheticTest is applied, **Then** its source becomes ready and its runs execute the tests.
2. **Given** the same Secret with an optional username, **When** the fetcher pulls, **Then** it authenticates with that username and token.
3. **Given** a private repository and no Secret reference, **When** the SyntheticTest is applied, **Then** its source is not ready with reason `Unauthorized`, or `NotFound` where the host hides private repositories as missing, and the documentation explains both.

---

### User Story 2 - Run tests from a private repository over SSH (Priority: P1)

A Developer prefers deploy keys. They create a Secret with an SSH private key and reference it from a git source with an SSH URL. Pulls from GitHub, GitLab and Bitbucket work with only the key. Pulls from a self-hosted server work once its host key is added to the Secret.

**Why this priority**: Deploy keys are the standard read-only credential for one repository, and the issue names SSH explicitly.

**Independent Test**: Apply one SyntheticTest with an SSH URL to GitHub and a Secret holding only a deploy key, and another against a self-hosted server with its host key in the Secret. Confirm both become ready. Remove the host key from the second Secret and confirm it fails as `Unauthorized`.

**Acceptance Scenarios**:

1. **Given** an SSH URL to GitHub, GitLab or Bitbucket and a Secret holding a valid private key, **When** the SyntheticTest is applied, **Then** its source becomes ready with no host keys supplied by the user.
2. **Given** an SSH URL to a self-hosted server and a Secret holding a private key and that server's host key, **When** the SyntheticTest is applied, **Then** its source becomes ready.
3. **Given** an SSH URL to a server whose host key is neither built in nor in the Secret, **When** the fetcher pulls, **Then** it does not connect, and the source is not ready with reason `Unauthorized` and a message saying how to add the host key.
4. **Given** both `ssh://host/path` and `user@host:path` URL forms, **When** they are applied, **Then** both work.

---

### User Story 3 - Credentials stay with the fetcher (Priority: P1)

A Cluster Operator needs assurance that git credentials are only used to pull, and never leak into runs, resources, logs, metrics or messages.

**Why this priority**: SyntheticTests and runs are visible to everyone who can read the namespace, and runs execute arbitrary test code. A leaked token or key is a real breach.

**Independent Test**: After successful and failed private pulls over https and SSH, search every Downlink resource, run definition, run pod, condition, log and metric for the token and a line of the key, and confirm none contains them.

**Acceptance Scenarios**:

1. **Given** any git-source SyntheticTest with a Secret reference, **When** its runs' pods are inspected, **Then** no pod mounts or receives the Secret.
2. **Given** successful and failed pulls, **When** every resource, log and metric Downlink writes is searched, **Then** no credential value is found.
3. **Given** two SyntheticTests that share a repository and ref but reference different Secrets, or Secrets in different namespaces, **When** both pull, **Then** they are pulled separately, and content pulled with one Secret is never served to the other test.

---

### User Story 4 - Git problems have reasons a Developer can act on (Priority: P2)

When a git pull fails, the SyntheticTest's source-ready condition gives a reason and a message that tell the Developer whether to fix the credentials, the URL, the ref, the path, the network or the host key.

**Why this priority**: 006 defines the condition. This story makes sure every common git failure lands on the right reason with a useful message.

**Independent Test**: Cause each failure below and confirm the reason and the content of the message.

**Acceptance Scenarios**:

1. **Given** a rejected or revoked token, or a rejected SSH key, **When** the fetcher pulls, **Then** the reason is `Unauthorized`.
2. **Given** a referenced Secret that does not exist, or lacks the key the URL scheme needs, **When** the fetcher pulls, **Then** the reason is `Unauthorized` and the message names the Secret and the missing key, never its contents.
3. **Given** an https URL with an SSH-key Secret, or an SSH URL with a token Secret, **When** the fetcher pulls, **Then** the reason is `Unauthorized` and the message says the credential kind does not match the URL scheme.
4. **Given** a ref or path that does not exist, or an abbreviated SHA, **When** the fetcher pulls, **Then** the reason is `NotFound`, and for an abbreviated SHA the message asks for the full SHA.
5. **Given** an unresolvable host or refused connection, **When** the fetcher pulls, **Then** the reason is `Unreachable`.

---

### User Story 5 - Documented examples to copy (Priority: P3)

A Developer copies a working example for their setup: a public repository (from 006), a private repository over https with a token, or a private repository over SSH with a key. The examples show how to create the Secret and which keys it must hold.

**Why this priority**: Makes the feature usable without reading code. The issue's first acceptance criterion is "public and private repo examples work".

**Independent Test**: Apply each private example as documented (after creating the Secret) and confirm it becomes ready and runs to success.

**Acceptance Scenarios**:

1. **Given** the published https and SSH examples, **When** the reader creates the Secret as documented and applies the example, **Then** each becomes ready and runs to success.

---

### Edge Cases

- **Credentials embedded in the URL** (`https://user:token@host/…`): not a supported way to supply credentials. The documentation says to use `secretRef`, and any such URL is redacted in every message and log.
- **Secret updated (token rotated)**: the next poll uses the new value. No re-apply of the SyntheticTest is needed.
- **Secret deleted after the source was ready**: the next pull fails `Unauthorized`. Runs continue on the last good commit per 006 FR-012, and the condition says why.
- **SSH key with a passphrase**: not supported. `Unauthorized`, with a message saying passphrase-protected keys are not supported.
- **SSH server on a non-standard port**: supported through the `ssh://host:port/path` form. Its host key must be supplied in the Secret, in `[host]:port` form.
- **Built-in host keys rotated by a provider**: pulls fail `Unauthorized` until Downlink ships the new keys. Until then, the user can add the new key to the Secret.
- **Host answers an unauthenticated request for a private repository with "not found"**: reported as `NotFound`. The documentation says to check `secretRef` when a private repository reports `NotFound`.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The fetcher MUST pull private git repositories using credentials from the Secret named by `spec.source.git.secretRef` in the SyntheticTest's namespace: a token (with optional username) for https URLs, and an SSH private key for SSH URLs. The expected Secret keys MUST follow Kubernetes' built-in Secret conventions and MUST be documented.
- **FR-002**: The fetcher MUST support SSH URLs in both `ssh://[user@]host[:port]/path` and `user@host:path` forms.
- **FR-003**: SSH connections MUST verify the server's host key and MUST fail as `Unauthorized` rather than connect when the key cannot be verified. Downlink MUST ship known host keys for GitHub, GitLab and Bitbucket. Known host keys supplied in the referenced Secret MUST be accepted in addition to the built-in ones. There is no option to skip verification. The documentation MUST say which hosts are built in and how to supply others.
- **FR-004**: The fetcher MUST read the referenced Secret at each pull, so rotated credentials take effect at the next poll without re-applying the SyntheticTest.
- **FR-005**: Only the fetcher MAY read the referenced Secret. Runs MUST NOT receive it in any form.
- **FR-006**: Credential values MUST NOT appear in the SyntheticTest, any run definition, the SyntheticTestRun, any condition or message, any log written by Downlink, or any metric. Messages MUST be stripped of credentials embedded in URLs.
- **FR-007**: Distinct sources for caching and sharing (006 FR-005) MUST include the credential: the namespace and name of the referenced Secret. Content pulled with one Secret MUST NOT be served to a SyntheticTest referencing a different Secret or a Secret in another namespace.
- **FR-008**: Git pull failures MUST map to source reasons as follows: rejected, missing or mismatched credentials, an unverifiable host key, or a passphrase-protected key → `Unauthorized`; repository, ref or path not found, or an abbreviated SHA → `NotFound`; host unresolvable or connection refused → `Unreachable`; time limit exceeded → `Timeout`; anything else → `Unknown`. Each message MUST say what to check.
- **FR-009**: A referenced Secret that is missing, or lacks the key the URL scheme needs, MUST produce `Unauthorized` with a message that names the Secret and the missing key and contains no Secret data.
- **FR-010**: The SyntheticTest API MUST NOT change. Git support uses the existing `spec.source.git` fields only.
- **FR-011**: The project MUST publish working example manifests for a private repository over https with a token and a private repository over SSH with a key, each including the Secret it needs. Together with 006's public example, these satisfy the issue's "public and private repo examples work".
- **FR-012**: User-facing documentation MUST include a git source guide covering the fields, ref resolution and the recorded revision, credential setup per URL scheme, built-in SSH hosts and how to add others, each reason a git pull can produce with its typical cause, and the limitations (no submodules, no large-file content, no passphrase-protected keys, no credentials in URLs).
- **FR-013**: ADR 0011 MUST be updated to list git as supported and to state the git revision (full commit SHA) and credential handling.

### Key Entities

- **Git Credentials Secret**: A Secret in the SyntheticTest's namespace holding either a token and an optional username (https), or an SSH private key and, for hosts that are not built in, known host keys (SSH). Read only by the fetcher.
- **Built-in Known Hosts**: The SSH host keys of GitHub, GitLab and Bitbucket that Downlink ships and keeps current.
- **Git Source**: The existing `spec.source.git` declaration (URL, ref, path, secretRef). Unchanged.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: The private https and SSH examples each become ready and run to success when applied as documented, in 100% of attempts against a healthy host.
- **SC-002**: SSH pulls from GitHub, GitLab and Bitbucket succeed with no user-supplied host keys, and pulls from a host with an unknown key fail as `Unauthorized` in 100% of attempts.
- **SC-003**: A search of SyntheticTests, run definitions, SyntheticTestRuns, run pods, conditions, Downlink logs and metrics after private pulls (successful and failed) finds zero credential values.
- **SC-004**: Each failure cause in User Story 4 produces its expected reason in 100% of trials, with a message naming what to check.
- **SC-005**: After a token is rotated in its Secret, the next poll uses the new token with no change to the SyntheticTest.
- **SC-006**: A Developer new to Downlink can go from a private repository of existing Playwright tests to a ready, scheduled, passing git-source probe in under 10 minutes using only the documentation.

## Assumptions

- **Depends on feature 006** for the fetcher, the source-ready condition, last-good behaviour, run downloads and run-level fetch failures.
- **Credential order follows ADR 0011.** Git has no common workload-identity mechanism, so only a Secret reference is offered, matching the schema from feature 003.
- **Secret keys**: `password` (token) and optional `username` for https (basic-auth style); `ssh-privatekey` and optional `known_hosts` for SSH (SSH-auth style).
- **Hosts are generic git servers.** No host-specific API is used.
- **Out of scope**: `git://` and local-path URLs, credentials embedded in URLs, passphrase-protected SSH keys, submodules, large-file storage, push webhooks.
