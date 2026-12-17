# Quickstart validation: fetch failure classification

These steps prove the feature end to end. For field shapes see [contracts/run-status.md](contracts/run-status.md), [contracts/api-runs.md](contracts/api-runs.md) and [contracts/metrics.md](contracts/metrics.md).

Only inline sources run today, so fetch failures are produced with hand-written Workflows that carry the `downlinklabs.io/synthetic-test` label and a `downlinklabs.io/source-type` annotation. The run reconciler treats them exactly like builder-produced Workflows.

## Prerequisites

- A kind (or similar) cluster with Argo Workflows v3.7 and an S3-compatible store reachable from the cluster. MinIO no longer publishes community images; the lab run used Versity Gateway (`docker.io/versity/versitygw`), which enforces credentials, and the operator and API server from this branch deployed (`make deploy` from `operator/`).
- An inline SyntheticTest named `probe` in namespace `default` (any passing test).
- `kubectl`, `argo`, `jq`, `curl`.

## 1. Automated checks

```sh
cd operator && make test   # classifier channels, reason table vs captured fixtures, sanitiser,
                           # reconciler: phase, fetchFailure, empty revision, counter, no probe observation
cd ../api && go test ./... # projection of fetchFailure; SourceFetchFailed does not block trigger
```

Expected: all pass.

## 2. Reported reason from a fetch step (US1, US2 channel 1)

Submit a Workflow whose `fetch-source` step writes `Unauthorized` to its `source-fetch-reason` output parameter and exits 1, followed by a `run` step that depends on it. Label it `downlinklabs.io/synthetic-test: probe` and annotate `downlinklabs.io/source-type: oci`.

```sh
kubectl get synthetictestrun <workflow> -o json | jq '.status | {phase, fetchFailure, source}'
```

Expected: `phase: SourceFetchFailed`, `fetchFailure.reason: Unauthorized`, `source.type: oci`, no `revision`. The `run` step never started (`argo get <workflow>` shows it Omitted/not run). Also confirms R2: Argo recorded the output parameter on the failed node. If it did not, the reason is `Unknown` and R2's fallback applies; record that in `quickstart-results.md`.

## 3. Failed fetch step without a reason (US2 scenario 7)

Repeat step 2 with a `fetch-source` step that exits 1 without writing the parameter.

Expected: `phase: SourceFetchFailed`, `fetchFailure.reason: Unknown`.

## 4. Test failure stays a test failure (US1 scenario 2, F2)

Edit `probe` so its test fails. Wait for a run.

Expected: `phase: Failed`, no `fetchFailure`, revision present. `synthetic_test_duration_seconds_count{test_name="probe",status="failed"}` increased by 1; `synthetic_source_fetch_failures_total` unchanged.

## 5. Input artifact failures, and capturing Argo messages (US2 channel 3, R3)

Submit Workflows whose `run` template has an S3 input artifact, annotated `downlinklabs.io/source-type: bucket`, one per case:

| Case | Setup | Expected reason |
|------|-------|-----------------|
| Missing key | key that does not exist | `NotFound` |
| Bad credentials | Secret with a wrong secret key | `Unauthorized` |
| Endpoint down | endpoint `nonexistent.invalid:9000` | `Unreachable` |
| Bad archive layout | `.tgz` created with `tar czf x.tgz -C dir .` (contains a `./` entry) | `InvalidBundle` |

A non-gzip file is **not** an error: Argo saves it as a plain file and the run continues, so it surfaces later as a test failure. That matches ADR 0011's non-obligation that sources do not validate content.

For each, copy `argo get <workflow> -o json | jq -r '.status.nodes[] | select(.templateName=="run") | .message'` into the matching `s3-<case>` entry's `message` in `operator/internal/controller/testdata/argo-messages.yaml` (as a `|-` literal block, verbatim) and re-run step 1 so the table is tested against the real text.

Expected: each SyntheticTestRun has `phase: SourceFetchFailed` and the expected reason. Messages contain no access key, secret, or query string. Every captured message starts with `init:`. For comparison, a failing test reports `main: Error (exit code 1)` and a failed report upload reports `wait: …`; neither is a fetch failure.

## 6. Metric (US3, SC-005)

```sh
kubectl -n <release-namespace> port-forward pod/<operator-pod> <metrics-port> &   # not svc/<release>-metrics or deploy/<release>: their selectors also match the API pod
curl -s localhost:<metrics-port>/metrics | grep -E 'synthetic_source_fetch_failures_total|synthetic_test_duration_seconds_count'
```

Expected: one series per (test, source_type, reason) from steps 2, 3 and 5, each count equal to the number of matching `SourceFetchFailed` runs. No `synthetic_test_duration_seconds` sample was added for those runs. Restarting the operator does not double count (annotation guard).

## 7. API server (FR-010)

```sh
curl -s <api>/api/v1/tests/default/probe/runs | jq '.. | objects | select(has("phase")) | {phase, fetchFailureReason, fetchFailureMessage}'
curl -s <api>/api/v1/runs/default/<workflow> | jq '{phase, fetchFailureReason, fetchFailureMessage}'
curl -s -X POST <api>/api/v1/tests/default/probe/trigger
```

Expected: fetch-failed runs show their reason and message; other runs show `null`. Trigger is accepted (not 409) when the latest run is `SourceFetchFailed`. `lastRunPhase` on the test is `SourceFetchFailed` after step 5.

## 8. Upgrade compatibility (FR-011, SC-007)

On a cluster with runs recorded by the previous release, upgrade and list them through the API.

Expected: same phases as before, `fetchFailureReason: null`, no errors.
