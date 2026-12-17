# Quickstart results

**Run**: 2026-12-17 on the lab cluster (`the-grid`), Argo Workflows v3.7.9

**Build**: operator, API and runner `sha-1cb8751` (main, PR #27 squash-merged). Chart `0.9.0-dev.1cb8751` (lab commit `e13f71c`; the lab was on chart `0.9.0-dev.0da3480`, whose CRD had no `status.fetchFailure`)

**Scratch namespace**: `downlink-quickstart`, created for the run and deleted afterwards. S3 store: Versity Gateway `v1.12.0` in the scratch namespace (MinIO no longer publishes community images)

| Section | Result | Evidence |
|---------|--------|----------|
| §1 Automated checks | PASS | `make test` and `make lint` (operator) and `go test ./...` (api) passed, both on PR #27 and on the follow-up branch with the classifier fix. |
| §2 Reported reason from a fetch step | PASS | `qs-fetch-reported`: `SourceFetchFailed` / `Unauthorized`, `source.type: oci`, no revision, `run` step never started. The reported message `…https://bot:s3cr3t@registry.example.com/tests` was recorded as `…https://registry.example.com/tests`. **Research R2 confirmed**: Argo v3.7.9 keeps output parameters on a failed step. |
| §3 Failed fetch step without a reason | PASS | `qs-fetch-noreason`: `SourceFetchFailed` / `Unknown`, message `main: Error (exit code 1)`. |
| §4 Test failure stays a test failure | PASS | After editing `probe` to fail, run `probe-1797477420` is `Failed`, no `fetchFailure`, revision changed from `sha256:879494588064…` to `sha256:1530e2659c49…`, `lastRunPhase: Failed`. |
| §5 Input artifact failures | **FAIL on `sha-1cb8751`, fixed on the follow-up branch** | Missing key, bad credentials and endpoint down ended `Error`, not `SourceFetchFailed`. Argo's real text is `init: Error (exit code 64): artifact tests failed to load: …`, which matched none of the provisional markers. See "Classifier fix" below. |
| §6 Metric | PASS for classified runs | `synthetic_source_fetch_failures_total` showed `oci/Unauthorized 1` and `oci/Unknown 2`, matching the three `SourceFetchFailed` runs, each annotated `fetch-failure-observed`. `synthetic_test_duration_seconds_count` for `probe`: `passed 11` = 11 `Succeeded` runs, `failed 7` = 5 `Error` + 2 `Failed` runs. No observation for the fetch-failed runs. Because of the §5 bug, the four S3 fetch failures were counted as failed tests. |
| §7 API server | PASS | `GET /runs/…/qs-fetch-reported` returns `SourceFetchFailed`, `fetchFailureReason: Unauthorized` and the sanitised message; succeeded runs return `null` for both. Run list: all 3 `SourceFetchFailed` runs carry a reason, no other run does. Right after `qs-fetch-last-phase` was recorded, `lastRunPhase` was `SourceFetchFailed` on the CR and via `GET /tests/…/probe`. `POST /trigger` returned `202` (the triggered run itself fails because of #25). |
| §8 Upgrade compatibility | PASS | Pre-upgrade runs of `httbin-synthetic` (20 `Succeeded`) and `httbin-synthetic-failure` (20 `Failed`, back to 2026-12-11) return HTTP 200 with unchanged phases and `fetchFailureReason: null`. |

## Captured Argo messages

| Case | Node message | On `sha-1cb8751` | With the fix |
|------|--------------|------------------|--------------|
| S3 missing key | `init: Error (exit code 64): artifact tests failed to load: The specified key does not exist.` | `Error` | `NotFound` |
| S3 bad credentials | `init: … failed to get file: The request signature we calculated does not match the signature you provided. …` | `Error` | `Unauthorized` |
| S3 endpoint down | `init: … dial tcp: lookup nonexistent.invalid on 10.43.0.10:53: no such host` | `Error` | `Unreachable` |
| Archive with a `./` entry | `init: Error (exit code 64): illegal file path: ./` | `Error` | `InvalidBundle` |
| Non-gzip file as `.tgz` | none; Argo saves the file and the run succeeds | `Succeeded` | unchanged (not a fetch failure) |
| `fetch-source` step hits deadline | `Pod was active on the node longer than the specified deadline` | `SourceFetchFailed` / `Unknown` | `Timeout` |
| Test pod hits deadline | same text | `Failed` | unchanged (known limit, research R3) |
| Test assertion fails | `main: Error (exit code 1)` | `Failed` | unchanged |
| Report upload fails after the tests ran | `wait: Error (exit code 64): failed to put file: … no such host;` | `Error` | unchanged |

## Classifier fix

The third check (input artifact on the test pod) no longer depends on Argo's wording. A run is a fetch failure when the `run` template declares input artifacts **and** its failed node's message starts with `init:`, the Argo container that loads input artifacts. The reason table picks the reason, with `Unknown` as the fallback. Three rows were added from the captured text (`longer than the specified deadline`, `signature we calculated does not match`, `illegal file path`). The seed fixtures were replaced with the captured messages above.

The fix is verified against the captured messages in unit tests only. Re-running §5 on the lab needs a build of the fix (tasks.md T031).

## Notes

- **Chart issue found, not caused by this feature**: the operator and API Deployments share selector labels (`app.kubernetes.io/name`, `app.kubernetes.io/instance`), so the operator Deployment's selector and the `downlink-metrics` Service's selector also match the API pod. `kubectl port-forward svc/downlink-metrics` and `deploy/downlink` both landed on the API pod and failed. In-cluster scraping works because the Service endpoints only list pods with the `metrics` port. The quickstart now port-forwards to the operator pod by name.
- Not exercised live: `UnsupportedMediaType` (no OCI fetcher yet) and an artifact download that times out on its own. Both are covered by reason-table unit tests.
