# Contract: API server run responses

Applies to every endpoint that returns `SyntheticTestRunView` (run listings and single-run responses). Additive.

```json
{
  "cluster": "prod-eu",
  "namespace": "checkout",
  "name": "checkout-flow-29411",
  "testName": "checkout-flow",
  "phase": "SourceFetchFailed",
  "startedAt": "2026-12-14T10:02:00Z",
  "finishedAt": "2026-12-14T10:02:11Z",
  "artifactUrl": null,
  "message": "failed to load artifacts: NoSuchKey: The specified key does not exist (s3://team-tests/checkout/)",
  "sourceType": "bucket",
  "sourceRevision": null,
  "fetchFailureReason": "NotFound",
  "fetchFailureMessage": "failed to load artifacts: NoSuchKey: The specified key does not exist (s3://team-tests/checkout/)"
}
```

| # | Guarantee |
|---|-----------|
| A1 | `phase`, `fetchFailureReason` and `fetchFailureMessage` match the SyntheticTestRun status. |
| A2 | `fetchFailureReason` and `fetchFailureMessage` are `null` for every phase other than `SourceFetchFailed`, and for runs created before the upgrade. |
| A3 | A `SourceFetchFailed` run is finished: it does not block `POST …/trigger` the way a `Running` run does. |
| A4 | `lastRunPhase` on SyntheticTest responses may be `SourceFetchFailed`. |
