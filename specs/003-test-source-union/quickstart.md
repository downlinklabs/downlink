# Quickstart: Validate the Source Union

Validation scenarios for this feature. Manifests and expected errors are in [contracts/synthetictest-source-api.md](./contracts/synthetictest-source-api.md).

## Prerequisites

- From `operator/`: `make manifests generate` has been run, and the diff to `config/crd/bases` and `charts/downlink/crds` is committed.
- For the cluster scenarios: a kind/k3d cluster with Argo Workflows installed, the new CRD applied (`make install`), and the operator running (`make run`).

## 1. Automated checks (no cluster)

```sh
cd operator
make test      # envtest: CEL/admission cases, reconciler condition + CronWorkflow cases, Type() unit tests
make lint
```

Expected: all pass. The envtest suite covers every row of the "Rejections at admission" table and both rows of the "Status surface" table.

## 2. Backwards compatibility (US1, SC-001)

1. Before upgrading the CRD, apply `config/samples/cache_v1alpha1_synthetictest.yaml` and save `kubectl get cronworkflow httbin-synthetic -n downlink -o yaml`.
2. Apply the new CRD and restart the operator.
3. Re-apply the same sample and run `kubectl diff -f` on it.

Expected: the apply succeeds, and `kubectl diff` shows no change. The CronWorkflow spec is identical to the saved copy. `status.conditions` shows `SourceSupported=True`.

## 3. Admission rejections (US3, SC-002, SC-003)

Apply each rejected manifest from the contract table with `kubectl apply -f`.

Expected: each one is rejected with the listed message, and `kubectl get cronworkflows` shows no new object.

## 4. Unsupported source type (US5, SC-005)

```sh
kubectl apply -f config/samples/synthetictest_git.yaml
kubectl get synthetictest <name> -o jsonpath='{.status.conditions[?(@.type=="SourceSupported")]}'
kubectl get cronworkflow <name>   # expect NotFound
```

Expected: `status=False`, `reason=UnsupportedSourceType`, and the message names `git`. Edit the test to use `inline` and re-apply. The condition flips to `True`, and the CronWorkflow appears within one reconcile.

## 5. Switching source type (FR-012)

Start from an inline test with a CronWorkflow, then edit it to use `oci`.

Expected: the CronWorkflow is deleted and the condition is `False`.

## 6. Documentation (US6, SC-006)

Read `decisions/0011-synthetictest-source-union.md` on its own.

Expected: a reviewer can state the three obligations (place tests, report revision, classified outcome) and the credential order.
