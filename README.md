# downlink

Test, measure and operationalize critical user paths with tools you're already using.

Synthetic testing is one of the most valuable assets in your operational toolbox. Downlink is here to help you
increase your footprint, and get the tests closer to your infrastructure. Write playwright tests for your applications,
run them in your cluster, monitor them with your tools, as often as you want, for pennies on the dollar.

- Wire playwright tests into your gitops workflows
- Run tests on a POSIX cron schedule, on demand, or event driven.
- Pull metrics into your prometheus compatible or OTLP backend.
- Define SLOs on critical user paths based on those metrics
- Quarantine flaky tests, debug failures with screenshots and trace view.
- Annotate tests with service names, teams and more.

## Get Started

- [Introduction](https://docs.downlinklabs.io/getting-started/introduction/)
- [Installation guide](https://docs.downlinklabs.io/getting-started/installation/)

## Test sources

A SyntheticTest declares exactly one source for its Playwright tests in `spec.source`:

| Source | Example | Status |
|--------|---------|--------|
| `inline` | [cache_v1alpha1_synthetictest.yaml](operator/config/samples/cache_v1alpha1_synthetictest.yaml) | Runs today |
| `git` | [synthetictest_git.yaml](operator/config/samples/synthetictest_git.yaml) | Runs through the fetcher (public repositories) |
| `bucket` | [synthetictest_bucket.yaml](operator/config/samples/synthetictest_bucket.yaml) | Schema only |
| `oci` | [synthetictest_oci.yaml](operator/config/samples/synthetictest_oci.yaml) | Schema only |

`inline` and `git` run in this release. Git sources are pulled by the **fetcher**, a separate component installed with the chart. It checks each repository once a minute, prepares each new commit once, and serves it to runs, so runs never contact the git host. The SyntheticTest's `SourceReady` condition shows whether its source is ready. If a pull fails while the declaration is unchanged, runs keep using the last good commit. See the [fetcher guide](packages/docs/src/content/docs/guides/fetcher.md).

A SyntheticTest using `bucket` or `oci` is accepted, but it reports `SourceSupported=False` in its status conditions and is not scheduled until that source's fetcher ships.

Credentials never go in the SyntheticTest. Use workload identity through a ServiceAccount where the source supports it, and fall back to `secretRef`, which names a Secret in the same namespace.

The full contract every source keeps is in [ADR 0011](decisions/0011-synthetictest-source-union.md).

### Which code did a run execute?

Every SyntheticTestRun records the source type and the immutable revision of the test code it ran. For inline sources, the revision is the SHA-256 of the inline code. For git sources, it is the full commit SHA, even when the SyntheticTest names a branch or tag.

```sh
kubectl get synthetictestrun <run> -o jsonpath='{.status.source}'
# {"revision":"sha256:9f86d0…","type":"inline"}

curl -s -H "Authorization: Bearer $API_KEY" $API/api/v1/runs/<namespace>/<run> | jq '{sourceType, sourceRevision}'
```

When a probe starts failing, compare the revision of the last passing run with the first failing one. If they are equal, the test code did not change and the cause lies elsewhere. If they differ, the test changed. Runs created before an operator upgrade that added this have no source information, and the API returns `null` for both fields.

### When the source can't be fetched

If a run cannot fetch its tests (bad credentials, missing object, storage down, or the fetcher unavailable), the SyntheticTestRun ends in the phase `SourceFetchFailed` with a reason such as `Unauthorized` or `Unreachable`, instead of `Failed`. Fetch failures are kept out of the probe metrics and counted on `synthetic_source_fetch_failures_total`, so a storage outage does not look like an application outage. See the [fetch failures guide](packages/docs/src/content/docs/guides/fetch-failures.md) for the reasons and recommended alerting.
