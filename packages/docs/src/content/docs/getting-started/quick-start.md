---
title: Quick Start
description: Write and run your first downlink synthetic test.
---

This guide walks you through creating a `SyntheticTest` resource with an inline Playwright test.

## Prerequisites

- downlink operator installed (see [Installation](/getting-started/installation/))
- A namespace for your tests

## Create a namespace

```bash
kubectl create namespace my-synthetics
```

## Write your first synthetic test

Create a `SyntheticTest` manifest with your Playwright test written directly in the `source.inline` field:

```yaml
apiVersion: downlinklabs.io/v1alpha1
kind: SyntheticTest
metadata:
  name: my-first-synthetic
  namespace: my-synthetics
spec:
  schedule: "*/5 * * * *"
  entrypoint: run
  container:
    name: playwright
  source:
    inline: |
      import { test, expect } from "@playwright/test";

      test("homepage loads", async ({ page }) => {
        await page.goto("https://your-app.example.com");
        await expect(page.locator("h1")).toBeVisible();
      });
```

Apply it to your cluster:

```bash
kubectl apply -f synthetic-test.yaml
```

## Verify it's running

```bash
kubectl get synthetictests -n my-synthetics
kubectl describe synthetictest my-first-synthetic -n my-synthetics
```

## Using test steps for metrics

The operator records the duration and pass/fail status of every run (`synthetic_test_duration_seconds`) with no changes to your test. For finer detail, wrap logical actions in `test.step()` calls. The runner emits per-step duration metrics (`synthetic_step_duration_seconds`) to your Pushgateway, so you can see which parts of a flow are slow. No imports beyond `@playwright/test` are needed:

```yaml
source:
  inline: |
    import { test, expect } from "@playwright/test";

    test("checkout flow", async ({ page }) => {
      await page.goto("https://your-app.example.com");

      await test.step("add to cart", async () => {
        await page.getByRole("button", { name: "Add to cart" }).click();
      });

      await test.step("complete checkout", async () => {
        await page.getByRole("link", { name: "Checkout" }).click();
        await expect(page.getByText("Order confirmed")).toBeVisible();
      });
    });
```

## View results in Grafana

Once runs are flowing, import the **Synthetic Tests** dashboard to see pass rate, p99 duration and step timings for every test:

![The Synthetic Tests dashboard in Grafana](../../../assets/grafana.png)

See the [Grafana dashboard guide](/guides/grafana-dashboard/) for setup.

## Next steps

- Set up the [Grafana dashboard](/guides/grafana-dashboard/)
- Enable [artifact storage](/getting-started/installation/#enable-artifact-storage) to capture screenshots and traces on failure
