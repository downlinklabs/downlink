import { Registry, Histogram, Pushgateway } from "@prometheus-io/client";
import { resolveTestSuite } from "./label-resolver.js";
import { deriveStepStatus } from "./status.js";
const STEP_BUCKETS = [0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30];
export default class SyntheticsReporter {
    registry;
    stepHistogram;
    gateway;
    jobName;
    constructor(options = {}) {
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
        }
        else {
            this.gateway = null;
            process.stderr.write("[SyntheticsReporter] no PUSHGATEWAY_URL configured — metrics will not be pushed\n");
        }
    }
    onStepEnd(test, _result, step) {
        if (step.parent !== undefined || step.category !== "test.step")
            return;
        this.stepHistogram
            .labels(resolveTestSuite(test), test.title, step.title, deriveStepStatus(step), process.env["GRID_ENV"] ?? "unknown")
            .observe(step.duration / 1000);
    }
    async onTestEnd(_test, _result) {
        if (!this.gateway)
            return;
        try {
            await this.gateway.pushAdd({ jobName: this.jobName });
        }
        catch (err) {
            const msg = err instanceof Error ? err.message : String(err);
            process.stderr.write(`[SyntheticsReporter] push failed: ${msg}\n`);
        }
    }
}
//# sourceMappingURL=index.js.map