import { Registry, Histogram, Pushgateway } from "@prometheus-io/client";
import type {
  Reporter,
  TestCase,
  TestResult,
  TestStep,
} from "@playwright/test/reporter";
import { resolveTestSuite } from "./label-resolver.js";
import { deriveStepStatus } from "./status.js";

export interface SyntheticsReporterOptions {
  pushgatewayUrl?: string;
  jobName?: string;
}

const STEP_BUCKETS = [0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30];

export default class SyntheticsReporter implements Reporter {
  private registry: Registry;
  private stepHistogram: Histogram;
  private gateway: Pushgateway<"text/plain; version=0.0.4; charset=utf-8"> | null;
  private jobName: string;

  constructor(options: SyntheticsReporterOptions = {}) {
    const url = options.pushgatewayUrl ?? process.env["PUSHGATEWAY_URL"];
    this.jobName = options.jobName ?? "synthetic-tests";

    this.registry = new Registry();

    this.stepHistogram = new Histogram({
      name: "synthetic_step_duration_seconds",
      help: "Duration of individual test steps in seconds",
      labelNames: [
        "test_suite",
        "test_name",
        "step_name",
        "status",
        "environment",
      ],
      buckets: STEP_BUCKETS,
      registers: [this.registry],
    });

    if (url) {
      this.gateway = new Pushgateway(url, {}, this.registry);
    } else {
      this.gateway = null;
      process.stderr.write(
        "[SyntheticsReporter] no PUSHGATEWAY_URL configured — metrics will not be pushed\n",
      );
    }
  }

  onStepEnd(test: TestCase, _result: TestResult, step: TestStep): void {
    if (step.parent !== undefined || step.category !== "test.step") return;

    this.stepHistogram
      .labels(
        resolveTestSuite(test),
        test.title,
        step.title,
        deriveStepStatus(step),
        process.env["GRID_ENV"] ?? "unknown",
      )
      .observe(step.duration / 1000);
  }

  async onTestEnd(_test: TestCase, _result: TestResult): Promise<void> {
    if (!this.gateway) return;

    try {
      await this.gateway.pushAdd({ jobName: this.jobName });
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      process.stderr.write(`[SyntheticsReporter] push failed: ${msg}\n`);
    }
  }
}
