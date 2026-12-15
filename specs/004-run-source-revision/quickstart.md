# Quickstart validation: run source revision

These steps prove the feature end to end. For field shapes, see [contracts/run-status.md](contracts/run-status.md) and [contracts/api-runs.md](contracts/api-runs.md).

## Prerequisites

- A kind (or similar) cluster with Argo Workflows installed, and the operator and API server from this branch deployed (`make deploy` from `operator/`).
- `kubectl`, `jq`, `curl`.

## 1. Automated checks

```sh
cd operator && make test        # envtest + unit: resolver, builder annotations, ConfigMap naming/GC
cd ../api && go test ./...      # projection of status.source into the run view
```

Expected: all pass, and the inline golden CronWorkflow (`testdata/golden/inline_cronworkflow.yaml`) shows the new annotations and the content-addressed ConfigMap name.

## 2. Inline run records type and revision (US1, SC-001)

Apply an inline SyntheticTest with a `* * * * *` schedule. Wait for one run.

```sh
kubectl get synthetictestrun -l downlinklabs.io/synthetic-test=<test> -o json \
  | jq '.items[-1].status.source'
printf '%s' "$(kubectl get synthetictest <test> -o jsonpath='{.spec.source.inline}')" | shasum -a 256
```

Expected: `type: inline`, and `revision` equals `sha256:` + the computed hash.

## 3. Unchanged code gives the same revision; an edit gives a new one (US2, SC-003)

Let two runs complete, then edit `spec.source.inline` (for example, add a blank line) and let one more run complete.

Expected: the first two runs share a revision, and the third has a different one. `kubectl get cm -l downlinklabs.io/synthetic-test=<test>` shows the new `<test>-source-<h10>` ConfigMap. No `<test>-config` remains.

## 4. Mid-run edit does not change the recorded revision (FR-004)

Use a test that sleeps for 60 s. Trigger a run, and edit the inline code while it is running.

Expected: the run's `status.source.revision` matches the pre-edit hash.

## 5. API server exposes the fields (US3, SC-004, SC-005)

```sh
curl -s $API/api/v1/runs/<ns>/<run> | jq '{sourceType, sourceRevision}'
curl -s $API/api/v1/tests/<ns>/<test>/runs | jq '.runs[] | {name, sourceType, sourceRevision}'
```

Expected: the values match the CR status. A run created before the upgrade returns `null` for both and the request succeeds.

## 6. Revision present vs. empty on failures (FR-002, FR-003)

Apply an inline SyntheticTest whose `spec.container.image` doesn't exist (with `spec.container.name: playwright`, which the CRD requires once `container` is set), and run it. Argo leaves a pod in `ImagePullBackOff` running indefinitely, so end it with `kubectl patch workflow <wf> --type=merge -p '{"spec":{"shutdown":"Terminate"}}'`.

Expected: `status.source.type: inline` and `revision` set. The pod was created and the source volume was mounted, so content was placed even though the test never ran (research R6).

The empty-revision case (a Workflow that fails before any pod exists, or a fetch step that emits no `source-revision`) is hard to provoke on a live cluster. It is covered by the resolver unit tests in step 1.
