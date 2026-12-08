# Quickstart: Validating Operator-Emitted Probe Metrics

This guide walks through end-to-end validation of the feature once implemented.

## Prerequisites

- A running Kubernetes cluster with Downlink installed (Helm chart `≥ 0.4.0`)
- Argo Workflows deployed in the same cluster
- Prometheus scraping the operator pod's metrics endpoint
- `kubectl` configured to point at the cluster

---

## 1. Label an existing SyntheticTest

Add `environment` and `test_suite` labels to an existing `SyntheticTest`:

```yaml
apiVersion: downlinklabs.io/v1alpha1
kind: SyntheticTest
metadata:
  name: my-probe
  namespace: downlink
  labels:
    downlinklabs.io/environment: staging
    downlinklabs.io/test-suite: checkout-flows
spec:
  # ... existing spec unchanged
```

Apply it:
```bash
kubectl apply -f my-probe.yaml
```

---

## 2. Trigger a run

```bash
curl -X POST \
  -H "Authorization: Bearer <api-key>" \
  http://<downlink-api>:8082/api/v1/tests/downlink/my-probe/trigger
```

Wait for the run to complete:
```bash
kubectl get synthetictestruns -n downlink -w
```

You should see `phase: Succeeded` or `phase: Failed`.

---

## 3. Verify the idempotency annotation

```bash
kubectl get synthetictestruns -n downlink -o json | \
  jq '.items[].metadata.annotations["downlinklabs.io/probe-metric-observed"]'
```

Expected: `"true"` for the completed run.

---

## 4. Scrape the operator metrics endpoint

```bash
kubectl port-forward -n downlink deploy/downlink-operator 8443:8443

curl -k https://localhost:8443/metrics | grep synthetic_test_duration
```

Expected output (example):
```
# HELP synthetic_test_duration_seconds End-to-end duration of synthetic test runs in seconds
# TYPE synthetic_test_duration_seconds histogram
synthetic_test_duration_seconds_bucket{environment="staging",status="passed",test_name="my-probe",test_suite="checkout-flows",le="1"} 0
synthetic_test_duration_seconds_bucket{environment="staging",status="passed",test_name="my-probe",test_suite="checkout-flows",le="5"} 1
synthetic_test_duration_seconds_bucket{...le="10"} 1
...
synthetic_test_duration_seconds_bucket{...le="+Inf"} 1
synthetic_test_duration_seconds_sum{...} 3.421
synthetic_test_duration_seconds_count{...} 1
```

---

## 5. Trigger a second run and verify counter increments

```bash
curl -X POST -H "Authorization: Bearer <api-key>" \
  http://<downlink-api>:8082/api/v1/tests/downlink/my-probe/trigger
```

Wait for completion, then re-scrape:
```bash
curl -k https://localhost:8443/metrics | grep synthetic_test_duration_seconds_count
```

Expected: `synthetic_test_duration_seconds_count{...} 2` (incremented from 1).

---

## 6. Verify histogram_quantile works in Prometheus

After two runs, in Prometheus (or Grafana Explore):
```promql
histogram_quantile(0.95,
  sum by (le, test_name) (
    rate(synthetic_test_duration_seconds_bucket{test_name="my-probe"}[10m])
  )
)
```

Expected: a numeric value in seconds (e.g., `4.25`), **not NaN** and **not an empty series**.

---

## 7. Verify no double-counting on reconcile retry

Simulate a reconcile retry by deleting the operator pod:
```bash
kubectl delete pod -n downlink -l app.kubernetes.io/name=downlink
```

After the operator restarts and re-reconciles, the count must remain at 2 (not increment to 3):
```bash
curl -k https://localhost:8443/metrics | grep synthetic_test_duration_seconds_count
```

Expected: still `2`.

---

## 8. Verify Pushgateway no longer carries test-level metrics

```bash
curl http://<pushgateway>:9091/metrics | grep synthetic_test_duration_seconds
```

Expected: **no results** for `synthetic_test_duration_seconds`. Only `synthetic_step_duration_seconds` should appear.

---

## Running the envtest suite

```bash
cd operator
make test
```

All tests in `internal/controller/` must pass, including the new tests for probe metric emission and idempotency. The suite must follow the red-green-refactor cycle (Constitution §III).
