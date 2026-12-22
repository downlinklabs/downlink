# Quickstart validation: fetcher

This guide proves the feature end to end on the **lab cluster** (`the-grid`) against real GitHub. The repeatable and failure-injection cases run on **kind** (`make test-e2e`, step 1b). Shapes are in [contracts/](contracts/), and states in [data-model.md](data-model.md). Record results in `quickstart-results.md`, in 004's format.

## Prerequisites

- **Build**: a `dev-build.yml` build of this branch: operator, API, runner and **`downlink-fetcher`** at `sha-<short>` (multi-arch, since `the-grid` is arm64), plus the `<next-minor>-dev.<sha>` chart.
- **Lab deploy**: in `downlinklabs/lab`, `gitops/workloads/downlink/` bumps the chart dependency and image tags, and sets `downlink.fetcher.image: ghcr.io/downlinklabs/downlink-fetcher:sha-<short>` (`fetcher.enabled` defaults to true). The updated SyntheticTest CRD (new status fields) is applied first with `kubectl apply`, because Helm does not upgrade CRDs. ArgoCD syncs the rest.
  ```sh
  kubectl -n downlink get deploy downlink-fetcher && kubectl -n downlink rollout status deploy/downlink-fetcher
  ```
- **Public test content**: `examples/git-source/` on `main` of `downlinklabs/downlink` (added by this feature). For the branch-move steps, also commit a test to `synthetics/git-source-public/` in a **public** scratch repository you control. The lab repo is private, so 007 uses it.
- **Scratch namespaces**: `downlink-quickstart` and `downlink-quickstart-b`, created for the run and deleted afterwards.
- **Tools**: `kubectl` (context `the-grid`), `argo`, `jq`, `curl`, `git`.
- **#25**: triggered runs need `spec.container.image` set until #25 is fixed. Every sample below sets it to the lab runner image.

```sh
NS=downlink-quickstart; kubectl create ns $NS; kubectl create ns ${NS}-b
```

## 1a. Automated checks

```sh
cd operator && make test && make lint   # builder goldens W1–W6; reconciler R1–R10; resolver/ref order; archive
                                        # determinism; signed-URL verify; GC; Argo HTTP fixtures; sanitiser strips token
cd ../api && go test ./... && go vet ./...   # trigger 409 source_not_ready
```

## 1b. kind e2e

```sh
cd operator && make test-e2e
```

This installs Argo v3.7 and the chart from the tree, plus an in-cluster `git http-backend` fixture. It covers: ready and revision; branch move; path dir/file/root; last good while the fixture is scaled to 0; edited declaration not scheduled; fetcher scaled to 0 causing `Unreachable` runs; restart re-preparing content; cross-namespace download refused (403); 10 tests sharing one key (checks and pulls from metrics); and `Timeout` with `--pull-timeout=5s` against a hanging fixture. Expected: all pass, then the cluster is deleted.

## 2. Public repository, path and recorded revision (US1, US2, SC-001, SC-002)

Apply `operator/config/samples/synthetictest_git.yaml` (the public sample) in `$NS`.

```sh
kubectl -n $NS get synthetictest git-public -o wide   # Source column
kubectl -n $NS get synthetictest git-public -o json | jq '.status | {source, c: [.conditions[] | {type,status,reason}]}'
git ls-remote https://github.com/downlinklabs/downlink.git refs/heads/main
argo -n $NS submit --from cronwf/git-public --wait
kubectl -n $NS get synthetictestrun -l downlinklabs.io/synthetic-test=git-public -o json | jq '.items[-1].status | {phase, source}'
```

Expected:
- Within about a minute, `SourceReady=True`, and `status.source.revision` equals the `ls-remote` SHA. `status.source.history` has one entry.
- The CronWorkflow has that SHA as `source-revision` and the signed URL in `inputs.artifacts`.
- The run `Succeeded` with `source: {type: git, revision: <sha>}`.
- `kubectl logs <pod> -c main` shows only `examples/git-source` tests.
- The pod spec has no Secret volume and no init container besides Argo's.

## 3. Branch moves and pinned runs (US2, SC-003)

Point a second test, `git-move`, at your public scratch repository (`path: synthetics/git-source-public`). Then:

1. Push a commit. Within one poll interval, `status.source.revision` changes, and the CronWorkflow is updated (annotation and URL only).
2. Start a run with a 90 s test just before pushing again. That run records the **old** SHA, and the next run records the new one.
3. With no push, two runs record the same SHA.
4. Set `ref:` to an annotated tag. The revision is `git rev-parse <tag>^{commit}`.

## 4. Pull failures on the SyntheticTest, and last good (US3, SC-004, SC-005)

| Step | Edit to `git-move` | Expected |
|------|--------------------|----------|
| a | `ref: no-such-branch` (declaration changed) | `SourceReady=False/NotFound`, CronWorkflow deleted, trigger returns `409 source_not_ready` |
| b | back to `main` | `Ready=True`, CronWorkflow recreated |
| c | `ref: <7-char sha>` | `NotFound`, message asks for the full SHA |
| d | `path: nope` | `NotFound` |
| e | `url: https://nope.invalid/x.git` (new test, never ready) | `Unreachable`, no CronWorkflow |
| f | Make the scratch repo private for 10 minutes, **no edit** to the test | `SourceReady=False` (`NotFound` or `Unauthorized`), message ends `still serving last good revision …`, runs keep `Succeeded` on that SHA, and `downlink_fetcher_revision_age_seconds{test_name="git-move"}` rises above 600 |
| g | Make the repo public again | `Ready=True` at the next poll |

In none of these cases is a SyntheticTestRun `Failed` or `SourceFetchFailed` because of the pull.

## 5. Fetcher outage and restart (US4, SC-008)

```sh
kubectl -n downlink scale deploy/downlink-fetcher --replicas=0
argo -n $NS submit --from cronwf/git-public --wait
kubectl -n $NS get synthetictestrun <wf> -o json | jq '.status | {phase, fetchFailure, source}'
argo -n $NS get <wf> -o json | jq -r '.status.nodes[] | select(.templateName=="run") | .message'
kubectl -n downlink scale deploy/downlink-fetcher --replicas=1
```

Expected:
- While the server is down, the run is `SourceFetchFailed/Unreachable`, has no revision, its runner never started, `synthetic_source_fetch_failures_total{source_type="git",reason="Unreachable"}` goes up by 1, and the probe histogram is unchanged.
- After the server restarts (emptyDir, so the cache is lost), the logs show re-preparation, and the next run `Succeeded` on the same SHA with no user action.
- A run submitted during re-preparation, if you catch one, is `SourceFetchFailed/NotFound`.
- **Capture** the `run` node messages verbatim into `testdata/argo-messages.yaml`, replacing the seeded HTTP entries.

## 6. Download access (US6, SC-007)

```sh
URL=$(kubectl -n $NS get synthetictest git-public -o jsonpath='{.status.source.url}')
BASE=${URL%%\?*}
kubectl -n ${NS}-b run probe --rm -it --image=curlimages/curl --restart=Never -- \
  sh -c "curl -s -o /dev/null -w '%{http_code}\n' '$BASE'; \
         curl -s -o /dev/null -w '%{http_code}\n' '$BASE?token=AAAA'; \
         curl -s -o /dev/null -w '%{http_code}\n' '${BASE/downlink-quickstart/downlink-quickstart-b}?token=${URL##*token=}'"
```

Expected: `403`, `403`, `403`. A token for one namespace's path is not valid for another's. Then copy the same test into `${NS}-b` and confirm that test gets its own URL and token, and its runs succeed.

## 7. One pull serves many (US5, SC-006)

Apply 10 copies of `git-public` (`git-public-0`…`9`, each `schedule: "* * * * *"`). After 10 minutes:

```sh
kubectl -n downlink port-forward deploy/downlink-fetcher 8081 &
curl -s localhost:8081/metrics | grep -E 'downlink_fetcher_(checks|pulls)_total\{source_type="git"'
```

Expected: checks went up by about 10 (one per minute, not 100), and pulls by 0 if no push (or 1 per push). Every run `Succeeded`.

## 8. Upgrade and inline (SC-009)

- The inline tests in `the-grid-synthetics` keep running across the rollout. Diff their CronWorkflows before and after: empty.
- A git SyntheticTest applied before the rollout (`SourceSupported=False`) goes to `SourceReady=True` and gets scheduled with no edit.
- Setting `downlink.fetcher.enabled: false` makes git tests `SourceSupported=False` ("fetcher is not enabled") and removes their CronWorkflows. Restore it afterwards.

## Cleanup

```sh
kubectl delete ns $NS ${NS}-b
```

Delete the public scratch repository if you created one.
