> **Superseded 2026-12-20.** This research planned an in-pod `fetch-source` init container. The design moved to a separate source server (feature 006). R2 (Argo git artifact limits), R5 (shallow/blobless/sparse fetch), R6 (git error mapping), R7 (credential keys) and R8 (SSH host keys) still apply and carry into 006 and 007 planning. R1, R3, R4, R9 and R12 do not.

# Research: Git Test Source

**Feature**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md) | **Date**: 2026-12-16

Each entry records a decision, why it was made, and what was rejected. Argo behaviour cited here was read from the vendored `argo-workflows/v3@v3.7.14` source, the version in `operator/go.mod`.

## R1. Where the git fetch runs: a `fetch-source` init container on the `run` pod

**Decision**: The `run` template gets one user init container named `fetch-source`. It runs the Downlink fetcher image, fetches the repository and copies the content at `path` into an `emptyDir` volume that the main (runner) container mounts at `/app/tests`. Everything happens in one pod, so nothing has to move between pods.

**Rationale**:
- Scheduled runs are started by Argo's cron controller, not by the operator. Any ref lookup the operator did at reconcile time would pin every scheduled run to a stale commit (spec Assumption 1, FR-003). The lookup has to happen inside each run.
- An in-pod init container needs no artifact repository (artifact storage is optional) and no PVC (no StorageClass requirement, no provisioning delay).
- Downlink owns the fetch code. That gives subdirectory placement, the resolved SHA, built-in SSH host keys, explicit reason codes and secret-free messages. Argo's git input artifact can do none of these (R2).
- Argo runs user init containers after its own `init` container and before `main` and `wait`. A failed init container stops the pod before the runner starts, which satisfies the contract rule that a failed fetch must not start the test step.

**Alternatives considered**:
- *Operator resolves the ref and pins it in the Workflow* (the issue's proposal): works for on-demand runs but not scheduled ones. Rejected (see above).
- *Argo git input artifact on `run`, pinned to a SHA from a separate `ls-remote` step*: two network round trips, no subdirectory support, a full clone when pinning an arbitrary SHA, and no SSH host-key control (R2). Rejected.
- *Separate `fetch-source` pod plus a `run` pod*: files would need an artifact repository or a per-run PVC to cross pods. Rejected.
- *Argo `containerSet` template*: output parameters come only from the `main` container, so the fetcher could not report a reason. Status reporting for containers in a set is also less well understood. Rejected.

## R2. Why not Argo's git artifact driver

**Decision**: Do not use `wfv1.GitArtifact`.

**Rationale**: It checks out the whole repository at the artifact path, with no subdirectory option, so it fails FR-002. It does not report the SHA it checked out, which is the issue's own note. Its SSH host-key checking is either off (`insecureIgnoreHostKey`) or relies on a `known_hosts` file inside Argo's `argoexec` init container, which Downlink can only reach through `podSpecPatch`. That fails FR-010. Its errors arrive as generic artifact-load text that must be matched by pattern, instead of an explicit reason.

## R3. How a fetch failure reaches the classifier

**Decision**: A new, source-agnostic recognition shape: **a fetch init container on the `run` pod**. On failure the fetcher writes `<Reason>: <message>` to its termination message (`/dev/termination-log`) and exits non-zero. When an init container fails, Argo's `inferFailedReason` sets the `run` node's message to `fetch-source: <k8s reason> (exit code N): <termination message>`. See `workflow/controller/operator.go`, around lines 1696–1735; init containers come first in its priority order. `classifyFetchFailure` gets a channel that matches a failed `run` node whose message starts with `fetch-source:`. It parses the reported reason and falls back to `reasonFromMessage` and then `Unknown`.

Precedence becomes:
1. reported `source-fetch-reason` output parameter
2. failed `fetch-source` step node
3. **failed `fetch-source` init container on the `run` node** (new)
4. input-artifact failure on the `run` node

A pod that never starts the init container (for example `ImagePullBackOff` on the fetcher image) produces `Pod failed before fetch-source container starts due to …`. That also mentions `fetch-source` and is classified as a fetch failure, inferred from the text or `Unknown`, never as a test failure.

**Rationale**: Bucket (#19) and OCI (#20) can reuse this shape unchanged. The fetcher states its reason explicitly, so classification no longer depends only on matching Argo's text. The behaviour comes from Argo source code, not from guesswork, and is pinned by fixtures (R13).

**Alternatives considered**: Output parameters from the init container are not possible, because Argo only collects outputs from `main`. Reading Pod status from the operator would add API calls and a dependency on Pods. Rejected.

## R4. How the revision reaches the run record

**Decision**: The fetcher writes the full commit SHA to `/downlink/source/revision` on a second `emptyDir` (`source-meta`), mounted read-only into the main container. The `run` template declares an output parameter `source-revision` with `valueFrom.path: /downlink/source/revision` and `default: ""`. `resolveRevision` already prefers a reported `source-revision` (ADR 0011), so the recording path needs no change.

**Rationale**: Argo's `wait` container calls `SaveParameters` after `main` exits, whatever its exit code (`cmd/argoexec/commands/wait.go:43–64`). For paths on a volume mount it reads the file from the mirrored main filesystem (`executor.go:589–592`). A run whose tests fail therefore still reports its revision (004 FR-002). A separate volume keeps the test directory exactly the repository content, as the contract requires. The `default` stops a missing file from turning a placed run into an Argo error.

**Alternatives considered**: Declaring the SHA as an annotation is impossible because it is not known at build time. Writing it into the tests directory would pollute content the source owns. Rejected.

## R5. Fetch mechanics: git CLI, shallow, blobless, sparse

**Decision**: The fetcher is a small Go program that drives the `git` CLI.

```text
git init -q /tmp/repo
git -C /tmp/repo remote add origin <url>
git -C /tmp/repo fetch --depth=1 --filter=blob:none --no-tags origin <ref>
git -C /tmp/repo rev-parse FETCH_HEAD^{commit}      → revision
git -C /tmp/repo sparse-checkout set --no-cone /<path>   (skipped when path empty)
git -C /tmp/repo checkout -q --detach <revision>
cp -a /tmp/repo/<path>[/.] → /workspace/tests        (excluding .git)
```

Run with `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1` and `HOME=/tmp`, and no submodule recursion and no LFS smudge (`GIT_LFS_SKIP_SMUDGE=1`).

**Rationale**:
- Resolution and checkout use the same fetched object (`FETCH_HEAD`), so the recorded SHA is always the SHA whose files were placed (FR-004, SC-002). There is no separate `ls-remote` that could race a push.
- `--depth=1 --filter=blob:none` plus sparse checkout downloads one commit's tree, and blobs only under `path` (FR-012). That suits monorepos.
- Branches, tags and full SHAs all work as a fetch refspec. GitHub, GitLab and Bitbucket allow fetching a reachable full SHA (protocol v2). `^{commit}` peels annotated tags to the commit, so the revision is always a commit SHA (spec US2-AS4).
- The git CLI is the reference implementation. Its error text is stable and well known, and that text is what R6 maps from.

**Alternatives considered**: go-git (`github.com/go-git/go-git/v5`) keeps the image distroless, but its support for shallow fetch by SHA, partial clone and sparse checkout is incomplete. Rejected.

**Abbreviated SHAs**: the server cannot fetch these. They fail with `couldn't find remote ref`, which maps to `NotFound`. The message adds "use a full commit SHA". This is consistent with the spec ("if it cannot be resolved, `NotFound`").

**Path checks**: `path` is cleaned. An absolute path, or one that escapes the repository (`..`), is rejected as `NotFound` before any network call. A path that is missing at the resolved commit (`git cat-file -e <sha>:<path>` fails) is `NotFound`, with the path and the short SHA in the message.

## R6. Mapping git errors to reasons

**Decision**: The fetcher classifies with a data table, keyed by step and matched on stderr (case-insensitive). The first match wins:

| Reason | Matches (stderr / condition) |
|--------|------------------------------|
| `Timeout` | fetch context deadline exceeded; `operation timed out`; `timed out` |
| `Unreachable` | `could not resolve host`; `connection refused`; `network is unreachable`; `no route to host`; `could not resolve hostname` |
| `Unauthorized` | `authentication failed`; `could not read username`; `terminal prompts disabled`; `permission denied (publickey`; `host key verification failed`; `invalid username or password`; `http 401`/`403` (`the requested url returned error: 40[13]`); credential file missing or unreadable (checked before git runs) |
| `NotFound` | `repository not found`; `couldn't find remote ref`; `not found`; `does not appear to be a git repository`; `the requested url returned error: 404`; path missing at commit; invalid path |
| `Unknown` | anything else |

Some hosts answer an unauthenticated request for a private repository with "Repository not found", so that case becomes `NotFound` (spec US3-AS3 allows this). The docs say so.

**Rationale**: Explicit reasons from the source (R3) are more reliable than having the operator match text. The operator's existing `reasonRules` remain the fallback when the termination message has no recognised reason prefix.

## R7. Credentials

**Decision**: The Secret is referenced by `spec.source.git.secretRef` and uses the standard Kubernetes key names:

| URL scheme | Keys | Matches Secret type |
|------------|------|---------------------|
| `https://` | `password` (token, required), `username` (optional, default `x-access-token`) | `kubernetes.io/basic-auth` |
| `ssh://`, `user@host:path` | `ssh-privatekey` (required), `known_hosts` (optional) | `kubernetes.io/ssh-auth` |

The Secret is mounted as a `secret` volume with `optional: true` and `defaultMode: 0444`, **only on the `fetch-source` init container**, at `/etc/downlink/git-credentials`. The runner container never sees it.

- https: git gets the credentials from an inline `credential.helper` that reads the files. The token never appears in argv, the environment, the URL, or `.git/config`.
- SSH: the key is copied to `/tmp` with mode `0600` (ssh refuses keys that others can read), and `GIT_SSH_COMMAND=ssh -i <key> -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=<combined known_hosts> -o BatchMode=yes`.
- If the referenced Secret is missing, the `optional: true` volume mounts empty. The fetcher then fails `Unauthorized` with `secret "<name>" is missing key "password" (or does not exist)`. Without `optional`, a missing Secret leaves the pod stuck in `ContainerCreating` until the deadline, which would be misclassified. Hence `optional: true`.
- The credential kind must match the URL scheme. If it does not, the fetch fails `Unauthorized` with a message naming the expected key.

**Rationale**: Standard key names let users create the Secret with `kubectl create secret generic … --type=kubernetes.io/ssh-auth`. Mode `0444` is safe here because only the init container mounts the volume. It is needed because the fetcher runs as non-root UID 65532 and does not change the pod's `fsGroup`, which belongs to the user.

**Alternatives considered**: Environment variables from `secretKeyRef` leak into `kubectl describe pod`, and a missing key blocks pod start. `http.extraHeader` puts the token in argv. Both rejected.

## R8. SSH host keys (clarified 2026-12-16)

**Decision**: The fetcher embeds (`go:embed`) a `known_hosts` file with the published host keys of `github.com`, `gitlab.com` and `bitbucket.org` (ed25519, ECDSA and RSA where published). At run time it writes built-in keys plus the Secret's `known_hosts` (if any) to one file and enforces `StrictHostKeyChecking=yes`. There is no option to turn this off. A unit test checks the embedded file's fingerprints against the values copied from each host's documentation page (GitHub "SSH key fingerprints", GitLab "SSH host keys fingerprints", Bitbucket "Configure SSH and two-step verification" / `bitbucket.org` known hosts). When a host rotates its keys, a fetcher release updates them.

**Rationale**: SSH to the large hosts works with only a private key. Self-hosted servers can still be verified. Test code is never fetched from an unverified host.

## R9. Fetcher image and configuration

**Decision**:
- New binary `operator/cmd/fetch`, logic in `operator/internal/fetch`. A new `operator/Dockerfile.fetch` builds a static Go binary on `alpine` with `git`, `openssh-client`, `ca-certificates`, `USER 65532`.
- Image `ghcr.io/downlinklabs/downlink-fetch`, built in `dev-build.yml` (`sha-<short>`) and `release.yml` (`vX.Y.Z`, `latest`). It is versioned with the operator because the operator and fetcher share the termination-message and revision-file contract.
- `DefaultWorkflowBuilder` gets a `FetchImage` field. The operator and API server get a `--fetch-image` flag. The chart value `fetch.image` defaults to `ghcr.io/downlinklabs/downlink-fetch:v{{ .Chart.AppVersion }}` and is passed to both deployments.
- If `FetchImage` is empty, `git` is not in the supported set. The existing `SourceSupported=False` / `UnsupportedSourceType` condition explains why ("operator has no fetch image configured"), so nothing is scheduled.
- Init container settings: `runAsNonRoot`, `readOnlyRootFilesystem`, all capabilities dropped, a `/tmp` `emptyDir`, requests of `cpu: 50m, memory: 64Mi` and a memory limit of `256Mi`.

**Rationale**: The operator image is distroless and has no git. A separate small image keeps the runner image (which users may replace through `spec.container.image`) out of the fetch path. Following the memory note, GHCR is the only registry.

## R10. Fetch time limit

**Decision**: A fixed default of 2 minutes, enforced by the fetcher through `exec.CommandContext` around all git calls. The builder passes it as `--timeout` from `DefaultWorkflowBuilder.FetchTimeout`, which is set by a hidden operator and API flag `--fetch-timeout` (default `2m`, not exposed in the chart) so that e2e and quickstart runs can lower it. On timeout the fetcher kills git and reports `Timeout`. It is not configurable per SyntheticTest, because the spec rules that out as an API change.

**Rationale**: A blobless, depth-1, sparse fetch of a test directory normally takes seconds. 2 minutes covers slow hosts and large trees while staying well inside any realistic schedule interval.

## R11. Message sanitisation in two places

**Decision**: Move `sanitiseFetchMessage` and `stripURLSecrets` from `internal/controller/fetch_failure.go` into a new `operator/internal/redact` package, used by both the fetcher (before writing the termination message) and the controller (on ingest, as today). The fetcher also replaces any occurrence of the token or key file contents it read with `[REDACTED]` before writing.

**Rationale**: Defence in depth (FR-009, SC-005). The termination message is visible in Pod status before the operator ever sanitises it.

## R12. Reconciler changes

**Decision**:
- `supportedSourceTypes` becomes configuration: the reconciler gets a `SupportedSources` set, built in `main.go` from `DefaultWorkflowBuilder.SupportedSourceTypes()` (inline always, git when `FetchImage != ""`). `requireRunnableSource` in the builder uses the same method, so the builder and reconciler cannot disagree.
- `ensureInlineSourceConfigMap` runs only for inline sources. Pruning removes inline ConfigMaps once a test switches to git (spec edge case).
- No new Kubernetes API calls on the run path. No new RBAC: the Secret is mounted by the kubelet, not read by the operator.

## R13. Fixtures and verification

**Decision**: Add git `fetch-source` init-container messages to `operator/internal/controller/testdata/argo-messages.yaml`, one per reason plus the `Pod failed before fetch-source container starts` case. Seed them from the format in R3, then replace them with text captured on the lab cluster (`the-grid`, Argo v3.7, real GitHub) during quickstart validation (R14), as 005 did. The fetcher's reason table is tested against a local `git daemon` / `file://` and HTTP fixtures (`httptest` serving 401/404, an unroutable address for `Unreachable`, a handler that hangs for `Timeout`).

## R14. Where the feature is verified: kind for e2e, the lab for the quickstart

**Decision**:
- **Automated e2e on kind** (`make test-e2e`, the existing `operator-test-e2e.yml` job). The suite installs Argo Workflows v3.7 and loads operator and fetcher images built from the tree. It deploys an in-cluster git server fixture: one small pod serving a seeded repository over smart HTTP with basic auth (`git http-backend`) and over SSH (`sshd` with a host key generated per run, whose public key the test puts in the Secret's `known_hosts`). SyntheticTests in the e2e override `spec.container` with a light image that lists `/app/tests` and exits 0 or 1, so kind does not need Chromium. Covered there: public fetch plus revision, branch move, path, a test failure keeping the revision, https and SSH auth, an unknown SSH host key, and `NotFound`, `Unauthorized`, `Unreachable` and `Timeout` (a listener that never answers, with `--fetch-timeout=5s`).
- **Manual quickstart on the lab cluster `the-grid`**, deployed through the lab repo's GitOps with a `sha-<short>` dev build. The **lab repo `downlinklabs/lab`** (private) holds the test code under `synthetics/git-source/`, which exercises real GitHub https and SSH auth, GitHub's host keys, and GitHub's error text for fixture capture. The public sample points at `examples/git-source` in the public `downlinklabs/downlink` repo.

**Rationale**: kind is hermetic and repeatable, and it can simulate the failures GitHub cannot (timeouts, unknown host keys). The lab proves the real path end to end against GitHub on arm64 and real Argo, as 004 and 005 were validated. It also catches multi-arch image problems.

