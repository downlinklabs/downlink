# Contract: `SyntheticTestRun.status` for fetch failures

## Shape

```yaml
apiVersion: downlinklabs.io/v1alpha1
kind: SyntheticTestRun
status:
  phase: SourceFetchFailed
  finishedAt: "2026-12-14T10:02:11Z"
  message: "failed to load artifacts: NoSuchKey: The specified key does not exist (s3://team-tests/checkout/)"
  source:
    type: bucket            # revision omitted: nothing was placed
  fetchFailure:
    reason: NotFound
    message: "failed to load artifacts: NoSuchKey: The specified key does not exist (s3://team-tests/checkout/)"
```

## Guarantees

| # | Guarantee |
|---|-----------|
| F1 | A run whose source could not be fetched has `phase: SourceFetchFailed`; its test step never started. |
| F2 | A run whose source was placed never has `phase: SourceFetchFailed`. |
| F3 | `fetchFailure` is present iff `phase` is `SourceFetchFailed`. |
| F4 | `fetchFailure.reason` is always one of `Unauthorized`, `NotFound`, `Timeout`, `Unreachable`, `InvalidBundle`, `UnsupportedMediaType`, `Unknown`. |
| F5 | `fetchFailure.message` and `message` are at most 1024 bytes and contain no URL userinfo, URL query strings, or secret-like `key=value` pairs. |
| F6 | `source.revision` is empty on every `SourceFetchFailed` run. |
| F7 | `SyntheticTest.status.lastRunPhase` is `SourceFetchFailed` when the latest run ended that way. |
| F8 | Inline runs never end in `SourceFetchFailed`. |
| F9 | Runs created before the upgrade keep their phase and have no `fetchFailure`. They are never reclassified. |

## Consumer guidance

Treat `SourceFetchFailed` as "did not test", not as "test failed". Code that switches on phase should handle it explicitly; a default branch that treats unknown phases as failures reintroduces the problem this feature solves.
