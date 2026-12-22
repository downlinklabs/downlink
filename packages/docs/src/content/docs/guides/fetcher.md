---
title: The fetcher
description: How downlink pulls tests from git, caches each revision and serves it to runs, and what happens when a pull fails.
---

A `SyntheticTest` can read its Playwright tests from a git repository instead of embedding them inline. downlink does not clone the repository in every run. A separate component, the **fetcher**, does the pulling:

```text
git host ──(check every poll interval, fetch each new commit once)──► fetcher ──(prepared archive, signed URL)──► run
```

1. The fetcher checks each source for a new commit once per poll interval (default 1 minute), and straight away when you edit `spec.source`.
2. When the ref has moved, it fetches only that commit and only the files under `path`. It packs them into an archive and keeps the last three revisions.
3. It records the commit on the SyntheticTest in `status.source`. The operator pins the CronWorkflow to that commit.
4. Each run downloads the prepared archive from the fetcher into `/app/tests`. Runs never contact the git host.

The fetcher is installed and enabled by default with the Helm chart. Credentials for private repositories, SSH and verified host keys come in a later release. Today the fetcher supports public repositories over `https://` (or `http://` for git servers inside the cluster).

## Declare a git source

```yaml
apiVersion: downlinklabs.io/v1alpha1
kind: SyntheticTest
metadata:
  name: git-public
spec:
  schedule: "*/5 * * * *"
  entrypoint: run
  source:
    git:
      url: https://github.com/downlinklabs/downlink.git
      ref: main                # branch, tag or full commit SHA
      path: examples/git-source  # directory or single file; empty means the whole repository
```

- **`ref`** can be a branch, a tag (annotated tags resolve to their commit) or a full commit SHA. Abbreviated SHAs are rejected with a message asking for the full SHA.
- **`path`** can be a directory, whose contents become `/app/tests`, or a single file. Leave it empty for the repository root.
- Submodules and Git LFS content are not fetched.

Fetching a specific commit relies on the host allowing it. GitHub, GitLab and Bitbucket do. If another host refuses, the source reports `NotFound`.

## Is my source ready?

```sh
kubectl get synthetictest
# NAME         SCHEDULE      SOURCE   LAST RUN    AGE
# git-public   */5 * * * *   Ready    Succeeded   3d

kubectl get synthetictest git-public -o jsonpath='{.status.source.revision}'
```

The `SourceReady` condition tells you where a git source stands:

| Status / reason | Meaning | Scheduled? |
|-----------------|---------|-----------|
| `Unknown` / `Pending` | The fetcher has not prepared this source declaration yet. | No |
| `True` / `Ready` | Runs execute the commit in `status.source.revision`. | Yes |
| `False` / `NotFound` | The repository, ref or path does not exist (or a private repository hides itself as missing). | See below |
| `False` / `Unreachable` | The host cannot be resolved or refuses connections. | See below |
| `False` / `Unauthorized` | The host rejected the request. Private repositories need the credentials support of a later release. | See below |
| `False` / `Timeout` | The pull did not finish within the pull timeout (default 2 minutes). | See below |
| `False` / `Unknown` | Anything else, including SSH URLs and `secretRef`, which are not supported yet. | See below |

### What happens to runs when a pull fails

- **If the source declaration is unchanged since the last successful pull**, runs keep executing the last good commit. The condition message ends with `still serving last good revision <sha>`. A git host outage therefore doesn't turn every probe red, and the condition makes the outage visible.
- **If you just edited the source** (URL, ref, path or Secret reference) **or it has never been ready**, nothing is scheduled until a pull succeeds. downlink never runs content from an old declaration under a new one. On-demand triggers return `409 source_not_ready`.

### After a push

A run uses the newest commit the fetcher has seen, so a push can take up to one poll interval (plus the time to pull it) to reach runs. Every run records the exact commit it executed in `status.source.revision`. A run created just before the fetcher picked up a new commit keeps the older one.

## When a run cannot download its tests

Pull failures never create failed runs. A run only fails to fetch when it cannot download the prepared archive from the fetcher. It then ends in `SourceFetchFailed` (see [fetch failures](/guides/fetch-failures/)):

| Reason | Typical cause |
|--------|---------------|
| `Unreachable` | The fetcher is down or restarting. |
| `NotFound` | The fetcher restarted without persistent storage and is still re-preparing that revision. |
| `Unauthorized` | The download URL's signature is invalid, for example after the signing key was rotated and before the operator re-rendered the schedule. |
| `Timeout` | The download took too long. |

After a restart, the fetcher re-prepares every revision it is still offering, with no action needed.

## Who can download prepared tests

Prepared archives are served inside the cluster only. The chart creates no Ingress. Every download URL carries a signature scoped to one SyntheticTest and one revision, so a pod in another namespace cannot download a team's tests. Seeing a valid URL requires read access to that namespace's SyntheticTests or Workflows, which already grants access to the test. Requests without a valid signature get `403`, whether or not the test exists.

For defence in depth you can also enable a NetworkPolicy (`fetcher.networkPolicy.enabled`). It limits ingress to the download and metrics ports, but the signatures are what enforce access.

## Installation values

| Value | Description | Default |
|-------|-------------|---------|
| `fetcher.enabled` | Run git sources. When `false`, git tests report `SourceSupported=False` and are not scheduled. | `true` |
| `fetcher.image` | Fetcher image | `""` |
| `fetcher.pollInterval` | How often each source is checked | `1m` |
| `fetcher.pullTimeout` | Time limit for one check or pull | `2m` |
| `fetcher.persistence.enabled` | Keep prepared archives on a PVC instead of an `emptyDir` | `false` |
| `fetcher.networkPolicy.enabled` | Restrict ingress to the download and metrics ports | `false` |

The signing key is generated on first install into the Secret `<release>-downlink-fetcher-signing` and kept across upgrades. To rotate it, delete the Secret, run `helm upgrade`, then `kubectl rollout restart deploy/<release>-downlink-fetcher`. The fetcher reads the key at startup and re-signs every URL it offers on its next pass, and the operator re-pins the schedules.

Helm does not upgrade CRDs. Apply the updated SyntheticTest CRD with `kubectl apply -f charts/downlink/crds/` before `helm upgrade`.

For raw-manifest installs (`make deploy`), the signing key Secret `synthetics-operator-fetcher-signing` is created by `make deploy`. If you apply `dist/install.yaml` yourself, create it first:

```sh
kubectl -n synthetics-operator-system create secret generic synthetics-operator-fetcher-signing \
  --from-literal=signing-key="$(head -c 48 /dev/urandom | base64)"
```

## Metrics

The fetcher serves metrics on port `8081`. The chart scrapes them when `metrics.serviceMonitor.enabled` is set.

| Metric | Meaning |
|--------|---------|
| `downlink_fetcher_checks_total{source_type,outcome}` | Checks of a distinct source (`unchanged`, `updated` or a reason). Tests that share a repository and ref share checks. |
| `downlink_fetcher_pulls_total{source_type,outcome}` | Commits fetched from a host (`success` or a reason). |
| `downlink_fetcher_revision_age_seconds{namespace,test_name}` | Time since a test's source was last checked successfully. |
| `downlink_fetcher_download_requests_total{code}` | Download API requests by HTTP status. |
| `downlink_fetcher_store_bytes` | Size of the prepared archives the fetcher holds. |

Suggested alerts:

```yaml
- alert: DownlinkSourceStale
  expr: downlink_fetcher_revision_age_seconds > 900
  for: 5m
  labels: { severity: warning }
  annotations:
    summary: "{{ $labels.namespace }}/{{ $labels.test_name }} source not refreshed for 15 minutes"
- alert: DownlinkFetcherDown
  expr: sum(rate(synthetic_source_fetch_failures_total{reason="Unreachable"}[5m])) > 0
  for: 5m
```

## Triggered runs

Until [#25](https://github.com/downlinklabs/downlink/issues/25) is fixed, runs triggered through the API do not get the operator's default runner image. Set `spec.container.image` on SyntheticTests you trigger on demand.
