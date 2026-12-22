# Downlink

A Kubernetes-native synthetic monitoring platform. Teams write standard Playwright tests, deploy them as CRDs, and run them inside their own cluster on any schedule. Metrics flow into Prometheus; traces and screenshots go to S3. The operator owns the execution infrastructure; users own the browser compute.

## Language

### Core objects

**SyntheticTest**:
A Kubernetes Custom Resource that defines a synthetic monitoring test — its source, schedule, container config, and artifact storage settings. The unit of configuration for a test.
_Avoid_: test definition, monitor, check

**SyntheticTestRun**:
A Kubernetes Custom Resource that records the outcome of a single execution of a SyntheticTest. Created by the operator when an Argo Workflow with the `downlinklabs.io/synthetic-test` label completes. The unit of run history.
_Avoid_: test result, execution record, workflow run

**Probe**:
The runtime concept of a SyntheticTest executing against a target — what is being measured. Used in metric label context ("probe metrics", "probe frequency"). Not a Kubernetes object.
_Avoid_: test run (use SyntheticTestRun for the record), monitor check

**Runner**:
The pre-built container image that provides the Playwright runtime, browsers, and the Downlink reporter. Mounted with test source at startup. Users do not build or maintain this image.
_Avoid_: test container, playwright image

### Source models

**Inline Source**:
Test code embedded directly in `SyntheticTest.Spec.Source.Inline` as a string. One member of the source union, and the only source type the operator can currently run. Stored in etcd via a ConfigMap. Limited to a single file and ~1 MB; appropriate for onboarding and simple probes.
_Avoid_: embedded source, inline test

**Git Source**:
Tests read from a git repository, declared in `SyntheticTest.Spec.Source.Git` by repository URL, ref (default `main`) and path. Prepared by the Fetcher. Public repositories over http(s) today; private repositories and SSH arrive with #18.
_Avoid_: repo source, remote source

**Bucket Source** _(schema only)_:
Tests read from object storage (`s3`, `gcs` or `azure`), declared in `SyntheticTest.Spec.Source.Bucket` by provider and URL, with workload identity or a Secret reference for credentials. Supersedes the earlier planned S3 Source. Reported as unsupported until the bucket fetcher ships.
_Avoid_: S3 source, bundle source, remote source

**OCI Source** _(schema only)_:
Tests read from an OCI artifact in a container registry, declared in `SyntheticTest.Spec.Source.OCI` by artifact reference. Reported as unsupported until the OCI fetcher ships.
_Avoid_: image source, registry source

**Fetcher**:
The `downlink-fetcher` component that pulls external test sources, prepares each revision once, and serves it to runs over signed, cluster-internal URLs. The only component that contacts a source's storage. Writes only `SyntheticTest.status.source`. Defined in ADR 0012.
_Avoid_: source server, fetch step, puller

**Prepared Source**:
The archived content at a source's `path` for one resolved revision, held by the Fetcher and downloaded by runs into the runner's test directory. Kept for the current and two previous revisions.
_Avoid_: bundle, artifact (Argo artifacts and artifact storage mean other things)

**Source Ready**:
The `SourceReady` condition on a SyntheticTest with an external source: `Pending` until the Fetcher has prepared the current declaration, `Ready` with the offered revision, or `False` with a fetch-failure reason. While the declaration is unchanged, a failing source keeps serving its last good revision.
_Avoid_: source healthy, synced

**Source Contract**:
What every source type must do: place the tests in the runner's test directory, report the revision it placed, and finish successfully or with a classified fetch error. Defined in ADR 0011.
_Avoid_: fetcher interface, loader

### Execution

**Source Revision**:
The immutable identifier of the exact test content a SyntheticTestRun executed, recorded at `status.source.revision` alongside `status.source.type`. Equal revisions mean identical test code. Content hash (`sha256:<hex>`) for inline, commit SHA for git, version/ETag or manifest hash for bucket, manifest digest for OCI. Empty when the run ended before content was placed.
_Avoid_: version, ref, test hash

**Fetch Failure**:
A SyntheticTestRun that ended because its test source could not be fetched. Phase `SourceFetchFailed`, with a reason and a secret-free message in `status.fetchFailure`. Never counted as a test failure; counted on `synthetic_source_fetch_failures_total`.
_Avoid_: fetch error, source error, infra failure

**Fetch Failure Reason**:
Why a fetch failed, one of `Unauthorized`, `NotFound`, `Timeout`, `Unreachable`, `InvalidBundle`, `UnsupportedMediaType`, `Unknown`. Stable values for alerts and dashboards.
_Avoid_: error code, failure type

**CronWorkflow**:
The Argo Workflows object that implements the scheduled execution of a SyntheticTest. Owned and reconciled by the operator. One CronWorkflow per SyntheticTest.
_Avoid_: scheduled workflow, cron job

**Workflow**:
A one-shot Argo Workflows execution. Used for on-demand and CI-triggered runs. Distinct from CronWorkflow — no schedule, fires once.
_Avoid_: manual run, ad-hoc execution

**Reporter**:
The Playwright reporter plugin (`@downlink/synthetics/reporter`) baked into the Runner image. Subscribes to Playwright lifecycle hooks and pushes `synthetic_step_duration_seconds` to the Pushgateway. Test authors write zero instrumentation code.
_Avoid_: metrics plugin, instrumentation layer

**Probe Histogram**:
`synthetic_test_duration_seconds` — emitted by the operator (`SyntheticTestRunReconciler`) on each terminal `SyntheticTestRun`, not the reporter. Authoritative source for end-to-end test duration. Supports `histogram_quantile(rate(...))` queries because it accumulates in a long-running process. `synthetic_step_duration_seconds` continues to be pushed by the reporter via Pushgateway.
_Avoid_: test histogram (ambiguous — refers to step histogram in some contexts)

### Personas

**Cluster Operator**:
Installs and maintains the Downlink Helm chart and operator in a Kubernetes cluster. Owns infrastructure decisions: artifact storage, Pushgateway wiring, namespace configuration.
_Avoid_: platform engineer (too broad), admin

**Developer**:
Writes SyntheticTests to monitor critical user paths. Consumes probe metrics for SLO definitions and alerts. Does not manage cluster infrastructure.
_Avoid_: test author (too narrow — they also own the SLO)

**SRE**:
Writes SyntheticTests for systems that are not well-instrumented at the application layer. Cross-functional; may or may not own the cluster.
_Avoid_: platform SRE (too narrow)

## Example dialogue

> "The checkout probe failed twice in the last hour."
> "Was it the SyntheticTest failing or the CronWorkflow not scheduling?"
> "The SyntheticTestRun shows phase Failed — the Workflow ran, the test itself failed. Screenshots are in the ArtifactURL."
> "OK, so the Runner started fine. Can we trigger a one-shot Workflow to retest after the hotfix?"
