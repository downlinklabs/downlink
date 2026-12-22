# Research: Fetcher

**Feature**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md) | **Date**: 2026-12-20

Argo behaviour cited here was read from the vendored `argo-workflows/v3@v3.7.14` source, the version in `operator/go.mod`. Git findings carried over from the superseded 007 research are marked *(from 007 R#)*.

## R1. Shape: a separate controller and file server, with status kept on the SyntheticTest

**Decision**: A new binary `downlink-fetcher`, in its own Go module (`fetcher/`, added to `go.work` like `api/`) and run as its own Deployment. It imports `operator/api/v1alpha1` and `operator/pkg/redact` through the workspace. It is a controller-runtime manager with two parts:
1. a reconciler over **SyntheticTests with external sources** that resolves, pulls, prepares and garbage-collects content;
2. an HTTP server that serves prepared content to runs.

All state lives on the SyntheticTest, with **one writer per field**:
- the fetcher writes only `status.source` (revision, hash, digest, signed URL, history, `lastError`), with a patch that contains nothing else;
- the operator derives the `SourceReady` condition and the schedulable decision from it, so it remains the only writer of `conditions`.

This is the same pattern the run reconciler already uses for the last-run fields (`synthetictestrun_controller.go:152–159`).

**Rationale**:
- **It avoids complexity that isn't needed yet.** No new CRD to install and upgrade (Helm does not upgrade CRDs), no create/delete lifecycle or owner references in the operator, and one object to read when debugging.
- **Concurrent writes stay safe.** JSON merge patches on disjoint keys do not clobber each other. The only shared list, `conditions`, stays single-writer.
- **It fits the constitution.** Principle I: declared in the existing CRD, with state in its status. Principle II: pulling is artifact lifecycle, done outside both the run and the operator's reconcile path.
- **It is a separate Deployment** so a slow git host cannot block operator reconciles, the fetcher's storage and network access stay out of the operator, and it can be disabled.

**Alternatives considered**:
- *A dedicated `SourceArtifact` CRD, written by the operator and read by the fetcher* (Flux `GitRepository` style): cleaner relationally, and reusable by future consumers, but it adds a CRD, a lifecycle and a mirroring step that nothing needs yet. Rejected for now. `status.source` has the same shape such a resource's status would have, so moving to one later keeps the user-facing surface (`SourceReady`, `status.source.revision`) unchanged.
- *Fetching inside the operator manager*: reconciles would block on network I/O, the operator would gain storage and git, and the blast radius grows. Rejected (the separate-component reasoning of ADR 0010 applies).
- *Reusing Flux source-controller*: a hard dependency many clusters do not have. Rejected.

**Cost accepted**: the fetcher needs `patch` on `synthetictests/status` across the cluster. A single helper builds its only patch shape, and a unit test checks the exact patch body (data-model S5).

## R2. When to check, and how to share checks and pulls

**Decision**:
- A **source key** identifies a distinct source: `git|<normalised url>|<ref>`. 007 adds `|<secret namespace>/<secret name>`.
- The reconciler requeues each external-source SyntheticTest every `--poll-interval` (default `1m`), and at once when its generation changes. A predicate ignores status-only updates, including its own patches.
- A process-wide **resolver cache** remembers each source key's result (revision or error) with a TTL of one poll interval. `singleflight` collapses concurrent resolves of the same key. N tests that share a source key make one `ls-remote` per interval (SC-006).
- A **content store** keyed by `(source key, revision, path)` means each new revision is downloaded from the host once. Tests that share a source key but differ in `path` share one fetch of the commit (R4).
- A `ref` that is a full 40- or 64-hex SHA is immutable. It is resolved once and never checked again.

**Rationale**: Normal controller-runtime requeue behaviour, plus in-memory deduplication, meets FR-002 and FR-005 without a separate scheduler. A restart only costs one extra check per key.

## R3. Resolving a ref

**Decision**: Run `git ls-remote --symref <url> <ref> refs/heads/<ref> refs/tags/<ref> refs/tags/<ref>^{}` (`GIT_TERMINAL_PROMPT=0`), and choose with git's own order:
1. an exact `refs/...` match;
2. `refs/tags/<ref>`, using the peeled `^{}` commit for annotated tags;
3. `refs/heads/<ref>`.

A `ref` that looks like a full SHA is used as is. A `ref` matching `^[0-9a-f]{7,39}$` with no ref match is `NotFound`, with "use a full commit SHA". No match at all is `NotFound`.

**Rationale**: `ls-remote` is one small request and downloads no objects, so a check that finds nothing new costs almost nothing. It gives the commit, not a tag object (spec US2-AS5).

## R4. Pulling and preparing content

**Decision**: For each `(source key, revision)` not yet in the store:

```text
git init --bare <cache>/repos/<hash(source key)>.git          (once per source key)
git fetch --depth=1 --filter=blob:none origin <sha>
git worktree add --no-checkout <tmp> <sha>
git -C <tmp> sparse-checkout set --no-cone <union of paths of tests using this key>
git -C <tmp> checkout <sha>
for each path: deterministic tar.gz of <tmp>/<path> (a directory's contents, or the file) → content store
```

*(from 007 R5)* Run with `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_LFS_SKIP_SMUDGE=1`, no submodules, and a context bounded by `--pull-timeout` (default `2m`, FR-009).

`path` is cleaned. An absolute path or one that escapes the repository (`..`) is `NotFound` before any network call. A path missing at the commit is `NotFound` for that test only. Its siblings on the same key still succeed.

**Deterministic archives**: entries sorted, mtime set to the commit time, uid/gid 0, mode taken from git (0644 or 0755), no `.git`. The archive's SHA-256 is recorded as `status.digest`. The same commit and path always give the same digest, which makes tests and deduplication simple.

**Rationale**: Fetching by SHA pins the content to the resolved revision, so what gets prepared is exactly the recorded revision (FR-004). Blobless plus sparse checkout downloads one commit's tree and only the blobs under the needed paths. GitHub, GitLab and Bitbucket allow fetching a reachable SHA over protocol v2. Other servers fail `NotFound` with a hint, and the docs say so.

**Alternatives considered**: `git archive` on a blobless repository fetches missing blobs lazily, one by one. Rejected: slow for large paths. go-git lacks solid partial-clone and sparse support *(from 007 R5)*. Rejected.

## R5. Storage, retention and restart

**Decision**:
- Store layout under `--data-dir` (default `/var/lib/downlink-fetcher`):
  - `blobs/sha256/<digest>.tar.gz` (content-addressed, so identical content is stored once);
  - `repos/` (bare caches, safe to delete).
- `SyntheticTest.status.source.history` keeps the current and two previous `{revision, digest, sourceHash, url}` (FR-006).
- A GC pass after each reconcile, and every 10 minutes, deletes blobs that no `status.source.history` references, and repos whose source key no test uses.
- The default volume is an `emptyDir`. The chart option `fetcher.persistence.enabled` uses a PVC instead. The Deployment strategy is `Recreate` with one replica, so the store has a single writer.
- **On startup** the server lists all external-source SyntheticTests. For any history entry whose blob is missing, it prepares that exact revision again by fetching the pinned SHA (FR-007). Until that finishes, downloads return 404, which runs classify as `NotFound` (spec edge case).

**Rationale**: Content addressing gives cross-namespace deduplication on disk without serving across namespaces (R6 checks access per test). Keeping three revisions covers runs created just before a commit was picked up.

## R6. Download authorisation: signed URLs

**Decision**: Each history entry's download URL is:

```text
http://<service>.<ns>.svc:<port>/v1/artifacts/<namespace>/<name>/<revision>.tar.gz?token=<t>
t = base64url(HMAC-SHA256(key, "<namespace>/<name>/<revision>"))
```

The fetcher writes the URL into `status.source.url` (current revision) and into each history entry. The builder puts it in the CronWorkflow. The server recomputes the HMAC for the requested path, compares in constant time, and returns 403 on a mismatch or missing token. It returns 404 if the revision is not in that artifact's history or its blob is missing. The fetcher creates the key itself on first start, in a Secret in its own namespace, and reuses it afterwards (a namespaced Role: `create` on Secrets, `get` on that one name). An earlier design had the chart generate it with `lookup` and `randAlphaNum`; the lab quickstart showed Argo CD renders without cluster access, so `lookup` is always empty and every new commit rotated the key, causing `403`s after rollouts. Rotating the key (delete the Secret, restart the fetcher) re-signs every URL, and the operator re-renders the CronWorkflows.

**Rationale**:
- A pod in another namespace cannot produce a valid token. Seeing one requires reading that namespace's Workflows, CronWorkflows or SyntheticTests, and that already grants reading the test (FR-008, FR-019).
- The token is scoped to one test and revision. It is not a git credential, and it gives nothing beyond what namespace readers can already see.
- Argo's HTTP artifact can send headers only from Secrets (`HTTPArtifact.Headers` / `Auth`), so per-run projected ServiceAccount tokens cannot be attached without a custom init container. A signed URL needs nothing beyond Argo's built-in HTTP artifact.
- The token is in the query string, and 005's sanitiser already strips query strings from fetch-failure messages (FR-018). The server never logs query strings.

**Alternatives considered**:
- *TokenReview of projected ServiceAccount tokens*: needs an init container to attach the header. Rejected for now.
- *NetworkPolicy only*: cannot tell the namespace's own runs apart from other pods in it, and depends on the CNI. Offered as an optional chart addition, not as the control.

## R7. How runs download, and how the revision is recorded

**Decision**: For an external source, the builder emits on the `run` template:

```yaml
inputs:
  artifacts:
    - name: tests
      path: /app/tests
      http: { url: <status.source.url of the SyntheticTest> }
```

and sets `downlinklabs.io/source-revision: <status.source.revision>` on the Workflow (CronWorkflow `workflowMetadata`). This is ADR 0011's declared channel. Argo's executor untars tarball input artifacts automatically (`workflow/executor/executor.go:239–246`), so the runner sees the files directly in `/app/tests`. There is no ConfigMap volume and no init container.

**Rationale**:
- The revision is fixed in the spec of each Workflow created from the CronWorkflow, so a run always records the revision its URL points to, and a later commit only changes future runs (FR-015, US2-AS4).
- `resolveRunSource` / `resolveRevision` already handle a declared revision. It is used when a pod node exists and the run is not a fetch failure. **No change to run recording.**
- A failed download lands in 005's input-artifact channel (R8).

## R8. Classifying run download failures

**Decision**: Add fixtures for Argo's HTTP artifact errors to `testdata/argo-messages.yaml` and, where missing, rules to `reasonRules`:

| Case | Argo source | Message text (shape) | Reason |
|------|-------------|----------------------|--------|
| Server down | `dial tcp` | `… dial tcp 10.43.x.x:8080: connect: connection refused` | `Unreachable` (existing rule) |
| Service DNS missing | `no such host` | `… lookup downlink-fetcher…: no such host` | `Unreachable` (existing) |
| Revision not held | `http.go:58` `errors.New(CodeNotFound, res.Status)` | `404 Not Found` | `NotFound` (existing `404`) |
| Bad or missing token | `http.go:61` | `loading content from <url> failed with reason: 403 Forbidden` | `Unauthorized` (existing `403`) |
| Client timeout | `net/http` | `… Client.Timeout exceeded …` / `i/o timeout` | `Timeout` (add `client.timeout exceeded`) |

Seed from the Argo source and replace with text captured on the lab during the quickstart, as 005 did. The URL in these messages carries the token, and the existing sanitiser removes the query string before anything is stored (FR-018). A unit test asserts that.

## R9. Status on the SyntheticTest, and when to schedule

**Decision**:
- The fetcher writes `status.source` (data-model). The operator derives `SourceReady` from it (`Unknown`/`Pending`, `True`/`Ready`, `False`/`<lastError.reason>`, with "still serving last good revision …" when one exists).
- **Schedulable** ⇔ `status.source.revision != ""` **and** `status.source.sourceHash == ExternalSourceHash(spec.source)`. One function in `api/v1alpha1` is used by the operator, the fetcher and the trigger API.
  - Unchanged declaration plus a failed pull: still schedulable on the last good revision (FR-012).
  - Changed declaration with no success yet: not schedulable, so the operator deletes the CronWorkflow it owns (003's unsupported path) and recreates it when ready.
- **Trigger API**: `POST …/trigger` returns `409 Conflict` `source_not_ready` when the test is not schedulable. Otherwise the builder reads `status.source` like the operator does, so no new wiring is needed.

**Rationale**: The hash makes "unchanged declaration" exact. Keeping `SourceReady` with the operator keeps `conditions` single-writer.

**Risk, #25**: the trigger API's builder has no runner image or Pushgateway URL (#25), so a triggered run without `spec.container.image` fails, for git as for inline. This feature does not widen #25, but US1-AS6 needs `container.image` until it is fixed. The quickstart sets it.

## R10. Supported-type gating

**Decision**: An operator flag `--fetcher-enabled` (chart: `fetcher.enabled`, default `true`) adds `git` to the supported set. Without it, git keeps 003's `SourceSupported=False` / `UnsupportedSourceType` with "fetcher is not enabled". `WorkflowBuilder` stays pure: it builds a git Workflow only from a SyntheticTest whose `status.source.url` is set, and otherwise returns `ErrSourceNotReady`.

## R11. Accepted URL schemes in 006

**Decision**: `https://` and `http://`. Plain http is accepted for in-cluster git servers, and the kind e2e fixture uses it. `ssh://` and `user@host:path` are reported `SourceReady=False` / `Unknown` with "SSH sources require Downlink with git credentials support (#18)" until 007, and are never scheduled. Credentials are not read in 006, so `secretRef` is ignored with the same message.

## R12. Metrics

**Decision**: On the fetcher's `/metrics`:
- `downlink_fetcher_checks_total{source_type, outcome}`, where `outcome` ∈ `unchanged|updated|<Reason>`;
- `downlink_fetcher_pulls_total{source_type, outcome}`, where `outcome` ∈ `success|<Reason>`;
- `downlink_fetcher_revision_age_seconds{namespace, test_name}`, time since the last successful check of the test's source (in memory);
- `downlink_fetcher_download_requests_total{code}`.

There are no revision, URL or message labels (FR-021). Run-level `synthetic_source_fetch_failures_total` is unchanged and still counts runs that could not download.

## R13. Image, chart and RBAC

**Decision**:
- Image `ghcr.io/downlinklabs/downlink-fetcher` (alpine, `git`, `ca-certificates`, `USER 65532`, multi-arch), from `fetcher/Dockerfile` (built from the repo root, like `api/Dockerfile`). It is built in `dev-build.yml` and `release.yml` and versioned with the operator.
- The chart adds a Deployment (1 replica, `Recreate`), a ClusterIP Service (no Ingress, FR-017), a ServiceAccount, a ClusterRole, a namespaced Role for the signing key Secret (which the fetcher creates itself), and values `source.{enabled,image,pollInterval,pullTimeout,persistence,resources}`.
- ClusterRole: `synthetictests` get/list/watch, `synthetictests/status` patch, `events` create. **No Secret access in 006**; 007 adds `secrets` get.
- The operator's RBAC is unchanged.

## R14. Verification: kind e2e and the lab

**Decision**:
- **kind e2e** (`make test-e2e`): installs Argo v3.7 and the chart from the tree, with the fetcher enabled, and runs an in-cluster git server fixture (`git http-backend` over plain http). The e2e SyntheticTests override `spec.container` with a light image that lists `/app/tests`. Covered: ready plus revision, branch move, path, last good during an outage (fixture scaled to 0), changed declaration not scheduled, server outage making runs `Unreachable`, restart re-preparing content, cross-namespace download refused, shared-key deduplication (from metrics), and `Timeout` (a fixture that hangs, with `--pull-timeout=5s`).
- **Lab quickstart** (`the-grid`): the public sample against `examples/git-source` in `downlinklabs/downlink`, real GitHub behaviour, capturing Argo HTTP-artifact messages, and arm64 images.
