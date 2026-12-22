# 12. Fetcher: pull, cache and serve external test sources

Date: 2026-12-21

## Status

Accepted. Amends [0011](0011-synthetictest-source-union.md).

## Context

ADR 0011 lets a SyntheticTest declare a git, bucket or OCI source, but nothing could run one. The obvious designs each fail on something the epic (#14) cares about:

- **Fetch inside every run** (an init container, or Argo's git input artifact): source credentials end up in every run pod, which executes arbitrary test code. The git host is hit on every run, as often as every minute per test, which collides with host rate limits. A git host outage fails every probe. Argo's git artifact also cannot place a subdirectory, report the commit it checked out, or verify SSH host keys without disabling the check.
- **Resolve in the operator and pin the commit**: Argo's cron controller starts scheduled runs, not the operator, so the operator cannot place files in run pods. Pinning a commit at reconcile time without anything that holds the content just moves the fetch back into the run.

## Decision

A separate component, the **fetcher** (`downlink-fetcher`), pulls test content, caches a prepared copy per revision, and serves it to runs inside the cluster.

- **Separate module and Deployment.** The fetcher is its own Go module (`fetcher/`) in the workspace, its own image, and a single-replica Deployment (`Recreate`), enabled by default in the chart (`fetcher.enabled`). A slow git host cannot block operator reconciles, and git tooling stays out of the operator image.
- **State lives on the SyntheticTest, one writer per field.** The fetcher writes only `status.source` (revision, source hash, digest, signed URL, the last three revisions, `lastError`), with a merge patch containing nothing else. The operator derives the `SourceReady` condition and the scheduling decision from it, so it stays the only writer of `conditions`. There is no new CRD. `status.source` has the shape a standalone source resource's status would have, so it can move to its own CRD if a second consumer appears.
- **Pull once, serve many.** Each distinct source (git: URL and ref) is checked once per poll interval (default 1 minute) with `git ls-remote`, and immediately on a spec change. Each new commit is fetched once (`--depth=1 --filter=blob:none`, sparse checkout of the union of the paths tests use). It is packed into a deterministic archive per path, stored content-addressed, and kept for the current and two previous revisions.
- **Runs download a pinned revision.** The CronWorkflow declares the revision (`downlinklabs.io/source-revision`) and an Argo HTTP input artifact pointing at the fetcher. Argo unpacks it into `/app/tests`. Run recording uses ADR 0011's declared channel unchanged.
- **Signed URLs.** Each download URL carries an HMAC over namespace, test and revision, keyed by a Secret the chart generates once. Anything else gets `403`, before the fetcher reveals whether the test exists. The Service is ClusterIP only.
- **Pull problems are reported on the SyntheticTest.** A failed check or pull sets `SourceReady=False` with a reason from ADR 0011's fixed set. If the source declaration is unchanged since the last success, runs continue on the last good revision. If it changed or was never ready, nothing is scheduled, and on-demand triggers return `409 source_not_ready`.
- **Run-level fetch failures are downloads only.** A run whose download from the fetcher fails ends in `SourceFetchFailed` through ADR 0011's input-artifact shape (`Unreachable` while the fetcher is down, `NotFound` while it re-prepares after a restart).
- **Restart recovery.** Prepared content is not persistent by default. After a restart the fetcher re-fetches the exact revisions it is still offering, without re-resolving refs. Deterministic archives give the same digest.

## Alternatives considered

- **A `SourceArtifact` CRD**, written by the operator and read by the fetcher (Flux `GitRepository` style). Cleaner relationally and reusable, but it adds a CRD to install and upgrade, a lifecycle and a mirroring step that nothing needs yet. Deferred.
- **Reusing Flux source-controller.** A hard dependency many clusters do not have.
- **ServiceAccount token review for downloads.** Argo's HTTP artifact can only send headers from Secrets, so per-run tokens would need a custom init container.

## Consequences

- Git sources run when the fetcher is enabled. Bucket (#19) and OCI (#20) add a backend to the fetcher and reuse everything else.
- A run may use a commit up to one poll interval behind the branch head. Every run records the exact commit it executed.
- A git host outage no longer turns probes red. `downlink_fetcher_revision_age_seconds` and `SourceReady` make it visible instead.
- The fetcher needs `patch` on `synthetictests/status` cluster-wide. Its only write is the `status.source` patch, which a test pins.
- The fetcher is a single replica. While it is down, runs fail with `SourceFetchFailed` / `Unreachable`.
- Private repositories, SSH and credentials are #18. They add Secret access to the fetcher only. Runs never receive credentials.

Related: #14 (epic), #18 (git credentials), #19 (bucket), #20 (oci), #25 (trigger API runner image), #30 (this decision).
